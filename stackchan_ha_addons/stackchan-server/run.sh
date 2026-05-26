#!/bin/bash
# HA supervisor always writes add-on options to /data/options.json.
# Read with jq — no bashio dependency needed.

OPTIONS=/data/options.json

get() { jq -r --arg k "$1" --arg d "$2" '.[$k] // $d' "$OPTIONS"; }
# jq // treats false as missing; use this for boolean keys
get_bool() { jq -r --arg k "$1" --arg d "$2" 'if .[$k] != null then (.[$k] | tostring) else $d end' "$OPTIONS"; }

LOCAL_HOST=$(get local_host "127.0.0.1")
HA_MCP_TOKEN=$(get ha_mcp_token "")
AI_PROVIDER=$(get ai_provider "openai")
OPENAI_KEY=$(get openai_api_key "")
OPENAI_RT_MODEL=$(get openai_realtime_model "gpt-realtime-1.5")
OPENAI_VOICE=$(get openai_tts_voice "alloy")
GEMINI_KEY=$(get gemini_api_key "")
GEMINI_MODEL=$(get gemini_model "gemini-2.5-flash-native-audio-latest")
GEMINI_VOICE=$(get gemini_voice "Aoede")
GEMINI_ENABLE_TOOLS=$(get_bool gemini_enable_tools "true")
GEMINI_ENABLE_SEARCH=$(get_bool gemini_enable_search "false")
HISTORY_ENABLED=$(get_bool history_enabled "true")
HISTORY_MAX_RECENT=$(get history_max_recent "30")
HISTORY_SUMMARY_MODEL=$(get history_summary_model "gemini-2.5-flash")
SYSTEM_PROMPT=$(get system_prompt "You are StackChan, a friendly desktop robot assistant. Keep replies concise.")

mkdir -p /app/manifest/config
cat > /app/manifest/config/config.yaml <<EOF
server:
  address: ":12800"

logger:
  stdout: true
  level: "debug"

database:
  default:
    link: ""

jwt:
  secret: ""

admin:
  users: []

rsa:
  server:
    public:
    private:
  client:
    public:
    private:

xiaozhi:
  secret_key:
  generate_license_token:

ai:
  local_host: "${LOCAL_HOST}"
  local_port: 12800
  ha_ws_url: "ws://homeassistant:8123/api/websocket"
  ha_mcp_token: "${HA_MCP_TOKEN}"
  provider: "${AI_PROVIDER}"
  openai_api_key: "${OPENAI_KEY}"
  openai_realtime_model: "${OPENAI_RT_MODEL}"
  openai_tts_voice: "${OPENAI_VOICE}"
  gemini_api_key: "${GEMINI_KEY}"
  gemini_model: "${GEMINI_MODEL}"
  gemini_voice: "${GEMINI_VOICE}"
  gemini_enable_tools: ${GEMINI_ENABLE_TOOLS}
  gemini_enable_search: ${GEMINI_ENABLE_SEARCH}
  history_enabled: ${HISTORY_ENABLED}
  history_max_recent: ${HISTORY_MAX_RECENT}
  history_summary_model: "${HISTORY_SUMMARY_MODEL}"
  system_prompt: "${SYSTEM_PROMPT}"
EOF

echo "INFO: Starting StackChan AI server on :12800"
echo "INFO: local_host=${LOCAL_HOST}  provider=${AI_PROVIDER}"

exec /app/stackchan-server
