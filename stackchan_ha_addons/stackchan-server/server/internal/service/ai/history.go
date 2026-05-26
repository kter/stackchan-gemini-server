/*
SPDX-FileCopyrightText: 2026 M5Stack Technology CO LTD
SPDX-License-Identifier: MIT
*/

package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gctx"
)

const (
	historyDir         = "/data/conversations"
	historyPromptExtra = 8000 // max runes appended to the base system prompt
)

// ConversationTurn is one user utterance.
type ConversationTurn struct {
	TS   time.Time `json:"ts"`
	Text string    `json:"text"`
}

// ConversationHistory is the persisted state for one device.
type ConversationHistory struct {
	DeviceID     string             `json:"device_id"`
	Summary      string             `json:"summary,omitempty"`
	SummaryUntil *time.Time         `json:"summary_until,omitempty"`
	Recent       []ConversationTurn `json:"recent"`
}

// deviceMu serialises disk writes per device.
var deviceMu sync.Map // map[string]*sync.Mutex

func deviceLock(deviceID string) *sync.Mutex {
	v, _ := deviceMu.LoadOrStore(deviceID, &sync.Mutex{})
	return v.(*sync.Mutex)
}

func historyPath(deviceID string) string {
	safe := strings.NewReplacer(":", "_", "/", "_").Replace(deviceID)
	return filepath.Join(historyDir, safe+".json")
}

// LoadHistory reads history from disk; returns an empty history on first use.
func LoadHistory(deviceID string) (*ConversationHistory, error) {
	data, err := os.ReadFile(historyPath(deviceID))
	if os.IsNotExist(err) {
		return &ConversationHistory{DeviceID: deviceID}, nil
	}
	if err != nil {
		return &ConversationHistory{DeviceID: deviceID}, fmt.Errorf("history read: %w", err)
	}
	var h ConversationHistory
	if err := json.Unmarshal(data, &h); err != nil {
		return &ConversationHistory{DeviceID: deviceID}, fmt.Errorf("history parse: %w", err)
	}
	return &h, nil
}

// BuildAugmentedPrompt prepends conversation context to the base system prompt.
// Returns basePrompt unchanged when history is empty.
func BuildAugmentedPrompt(basePrompt string, h *ConversationHistory) string {
	if h == nil || (h.Summary == "" && len(h.Recent) == 0) {
		return basePrompt
	}

	var sb strings.Builder
	sb.WriteString(basePrompt)

	if h.Summary != "" {
		until := ""
		if h.SummaryUntil != nil {
			jst := time.FixedZone("JST", 9*3600)
			until = fmt.Sprintf("（%s まで）", h.SummaryUntil.In(jst).Format("2006-01-02"))
		}
		sb.WriteString(fmt.Sprintf("\n\n## これまでの会話の要約%s:\n%s", until, h.Summary))
	}

	if len(h.Recent) > 0 {
		sb.WriteString("\n\n## 直近のユーザー発話:")
		jst := time.FixedZone("JST", 9*3600)
		limit := len([]rune(basePrompt)) + historyPromptExtra
		for _, t := range h.Recent {
			line := fmt.Sprintf("\n- [%s] %s", t.TS.In(jst).Format("01-02 15:04"), t.Text)
			if len([]rune(sb.String()))+len([]rune(line)) > limit {
				break
			}
			sb.WriteString(line)
		}
	}

	return sb.String()
}

// AppendUserTurn appends a user utterance to the device's history file.
// Triggers background summarization when recent turns exceed the threshold.
func AppendUserTurn(deviceID, text string) error {
	mu := deviceLock(deviceID)
	mu.Lock()
	defer mu.Unlock()

	h, _ := LoadHistory(deviceID)
	h.Recent = append(h.Recent, ConversationTurn{TS: time.Now().UTC(), Text: text})

	if err := saveHistory(h); err != nil {
		return err
	}

	maxRecent := g.Cfg().MustGet(gctx.New(), "ai.history_max_recent", 30).Int()
	if len(h.Recent) > maxRecent {
		go summarizeOldTurns(deviceID)
	}
	return nil
}

// saveHistory atomically writes h to disk (temp → rename). Caller holds deviceLock.
func saveHistory(h *ConversationHistory) error {
	if err := os.MkdirAll(historyDir, 0755); err != nil {
		return fmt.Errorf("history mkdir: %w", err)
	}
	data, err := json.MarshalIndent(h, "", "  ")
	if err != nil {
		return fmt.Errorf("history marshal: %w", err)
	}
	tmp := historyPath(h.DeviceID) + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return fmt.Errorf("history tmp write: %w", err)
	}
	return os.Rename(tmp, historyPath(h.DeviceID))
}

// summarizeOldTurns compresses the older half of recent into summary via the
// Gemini generateContent REST API. Runs in a background goroutine.
func summarizeOldTurns(deviceID string) {
	ctx := gctx.New()
	cfg := g.Cfg()
	apiKey := cfg.MustGet(ctx, "ai.gemini_api_key", "").String()
	model := cfg.MustGet(ctx, "ai.history_summary_model", "gemini-2.5-flash").String()
	maxRecent := cfg.MustGet(ctx, "ai.history_max_recent", 30).Int()

	mu := deviceLock(deviceID)
	mu.Lock()
	defer mu.Unlock()

	h, err := LoadHistory(deviceID)
	if err != nil || len(h.Recent) <= maxRecent {
		return
	}

	splitAt := len(h.Recent) / 2
	toSummarize := h.Recent[:splitAt]
	keep := h.Recent[splitAt:]

	newSummary, err := callGeminiSummarize(ctx, apiKey, model, h.Summary, toSummarize)
	if err != nil {
		g.Log().Warningf(ctx, "[HIST] device=%s summarize failed: %v", deviceID, err)
		return
	}

	cutoff := keep[0].TS
	h.Summary = newSummary
	h.SummaryUntil = &cutoff
	h.Recent = keep
	g.Log().Infof(ctx, "[HIST] device=%s summarized %d turns, %d kept", deviceID, splitAt, len(keep))

	if err := saveHistory(h); err != nil {
		g.Log().Warningf(ctx, "[HIST] device=%s save after summarize: %v", deviceID, err)
	}
}

// callGeminiSummarize calls the Gemini generateContent REST API and returns a
// compact Japanese summary of the provided turns merged with the existing one.
func callGeminiSummarize(ctx context.Context, apiKey, model, existingSummary string, turns []ConversationTurn) (string, error) {
	jst := time.FixedZone("JST", 9*3600)
	var sb strings.Builder
	sb.WriteString("以下はStackChan（デスクトップAIロボット）へのユーザー発話の記録です。\n")
	if existingSummary != "" {
		sb.WriteString(fmt.Sprintf("既存の要約: %s\n\n", existingSummary))
	}
	sb.WriteString("新たな発話:\n")
	for _, t := range turns {
		sb.WriteString(fmt.Sprintf("- [%s] %s\n", t.TS.In(jst).Format("01-02 15:04"), t.Text))
	}
	sb.WriteString("\n上記を200文字以内の日本語で簡潔に要約してください。ユーザーが興味を持つトピックや繰り返し質問する内容を中心に。")

	reqBody := map[string]any{
		"contents": []map[string]any{
			{"role": "user", "parts": []map[string]any{{"text": sb.String()}}},
		},
		"generationConfig": map[string]any{"maxOutputTokens": 300},
	}
	reqData, _ := json.Marshal(reqBody)

	url := fmt.Sprintf(
		"https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent?key=%s",
		model, apiKey,
	)
	resp, err := http.Post(url, "application/json", bytes.NewReader(reqData)) //nolint:noctx
	if err != nil {
		return "", fmt.Errorf("summarize http: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("summarize API %d: %s", resp.StatusCode, string(body))
	}

	var result struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("summarize parse: %w", err)
	}
	if len(result.Candidates) == 0 || len(result.Candidates[0].Content.Parts) == 0 {
		return "", fmt.Errorf("summarize: empty response")
	}
	return strings.TrimSpace(result.Candidates[0].Content.Parts[0].Text), nil
}
