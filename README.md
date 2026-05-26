# stackchan-gemini-server

[StackChan](https://github.com/meganetaaan/stack-chan)（M5Stack CoreS3）を GCP always-free 枠の GCE e2-micro 上で動かすカスタムサーバーです。[rudyll/stackchan_ha_addons](https://github.com/rudyll/stackchan_ha_addons)（MIT License）をベースに、以下の機能を追加しています。

## 追加機能

- **会話履歴の永続化**: デバイスごとに発話を JSON ファイルに保存し、次回セッション開始時に system prompt に自動注入。長期記憶を Gemini REST API で要約
- **Search grounding**: Gemini の Google 検索連携を有効化可能
- **HA ツール連携**: Home Assistant WebSocket API との連携（オプション）

## 構成

| 項目 | 値 |
|---|---|
| マシンタイプ | GCE e2-micro（us-central1-a / always-free） |
| OS | Debian 12 |
| コンテナ | Docker（stackchan-server） |
| AI プロバイダー | Gemini Live API / OpenAI Realtime API（切替可） |
| モデル（デフォルト） | gemini-2.5-flash-native-audio-latest |

## 使い方

セットアップ手順は Qiita 記事を参照してください。

## ファイル構成

```
stackchan_ha_addons/
├── flash_nvs.py                    # NVS 書き換えスクリプト（upstream そのまま）
└── stackchan-server/
    ├── Dockerfile
    ├── run.sh                      # オプション読み込み・config.yaml 生成
    └── server/
        └── internal/service/ai/
            ├── history.go          # 会話履歴永続化（新規追加）
            ├── gemini_client.go    # inputAudioTranscription 追加
            ├── provider.go         # deviceID 受け渡し・history 注入
            └── ws_simulator.go     # STT バッファ蓄積・AppendUserTurn 呼び出し
```

## ベースプロジェクト

[rudyll/stackchan_ha_addons](https://github.com/rudyll/stackchan_ha_addons) — MIT License

本リポジトリのコードも MIT License で公開しています。
