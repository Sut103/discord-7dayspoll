---
name: implement-issue
description: ai:readyが付与されたIssueを、リーダーとしてワーカーへ委任しながら実装し、main宛PRの作成までを行う。Routineの「Issue: ラベル付き」トリガー、または「Issue #N を実装して」等で起動。
---

AGENTS.md の「Issue実装手順」を、以下のClaude Code固有事項に従って実行する。リーダー自身はコードを編集しない。

## 対象Issue

- Routineから起動した場合: トリガーのイベント情報からIssue番号を取得する
- 手動起動の場合: 引数のIssue番号。無ければ open かつ `ai:ready` のIssueのうち最古の1件

## GitHub操作

| 操作 | ツール |
|---|---|
| Issue取得 | `mcp__github__issue_read` |
| ラベル付け替え | `mcp__github__issue_write`（全置換のため既存ラベルを保持） |
| コメント | `mcp__github__add_issue_comment` |
| PR作成 | `mcp__github__create_pull_request`（base: `main`） |

投稿する文章は全て、CLAUDE.md「GitHub操作」に従い、投稿前に添削する。

## ブランチ

セッションに指定ブランチがあればそれを使う。無ければ `ai/<Issue番号>-<英語slug>` を `main` から作成する。

ワーカーへ委任する前に、CLAUDE.md の「コミットの作成者の設定」を実施する。

## 計画と調査

仕様の作成とコードの調査は、AGENTS.md「2. 計画と委任」に従う。調査ワーカーへ委任する場合は、CLAUDE.md「ラッパーの呼び出し」の手順で、役割 `investigate` と標準階層のモデル（GEMINI.md「モデル階層の対応」参照）を指定して起動する。Geminiを使用できない場合は、CLAUDE.md「系統の割り当て」に従い組み込みの `Explore` サブエージェントへ切り替える。

## 委任

作業単位は直列に委任する（同一作業ツリーでの競合を避けるため）。保護パス（CLAUDE.md「Geminiワーカーの起動」参照）に変更が及ぶ作業単位は、Geminiワーカーを用いず `implementer` へ委任する。

### 通常経路（Geminiワーカー）

CLAUDE.md「ラッパーの呼び出し」の手順で、役割 `implement` と作業単位の階層に対応するモデル（GEMINI.md「モデル階層の対応」参照）を指定して起動する。Geminiワーカーはコミットしないため、各段階の確認とコミットはリーダーが行う。ドキュメントのみ・CI設定のみの作業では、ステップ1・2を省略し、ステップ3は新規に起動する。

1. テストの作成のみをGeminiワーカーへ委任する（実装コードは変更させない）
2. リーダーが、検証コマンドで追加テストの失敗を、差分で変更の範囲を、それぞれ確認したうえで `test:` でコミットする
3. テストを通す実装とリファクタリングをGeminiワーカーへ委任する（ステップ1の `conversation_id` を指定して継続するか、新規に起動する）
4. リーダーが検証コマンドの成功と差分の範囲を確認し、実装をコミットする

- 各コミットには、CLAUDE.md「コミットの作成者の設定」に従い、`Worker-Model:` 行でワーカーのモデルを示す
- 差し戻しは同一 `conversation_id` で継続指示するか、上位階層のモデルで新規に起動する

### 代替経路（Claudeサブエージェントへの切り替え）

CLAUDE.md「終了コードとClaudeへの切り替え」の条件に該当した場合は、以降 `implementer` をAgentツールで起動して委任する。`model`・`effort` は CLAUDE.md の階層表に従って指定する。

- 切り替え前に作業ツリーの未コミットの変更を確認し、不要な変更を破棄する
- `implementer` はテストと実装のコミットを自ら行う。差し戻しは SendMessage で同一ワーカーへ継続指示するか、上位階層で新規に起動する
- `implementer` が自らコミットする場合は、`Worker-Model:` 行を付与しない
- テストのみコミット済みの作業単位で切り替える場合は、既存の `test:` コミットを前提として実装以降を委任する
- 所定の系統を代替した旨と理由を、PR作成時に本文の「補足」に記載する

## 検収

- Geminiワーカーを用いた場合は、委任のステップ2でリーダー自身がテストの失敗を確認済みであることをもってテストコミット時点の確認とする
- `implementer` がコミットまで行った場合は、作業ツリーを汚さないよう一時worktreeでテストコミット時点の失敗を確認する

```bash
dir=$(mktemp -d) && git worktree add "$dir" <test-commit-sha>
(cd "$dir/app" && go test ./...)   # 失敗を期待
git worktree remove --force "$dir"
```

HEADでは検証コマンドの成功を確認する。

## セルフレビュー

`self-review` スキルを実行する。その際、実装に用いた系統（Gemini または Claude）を伝える。

## 完了時の出力

PRのURL、ラベル遷移の結果、未解決事項の有無、およびGeminiワーカーを使用した場合はトークン使用量を簡潔に報告して終了する。マージ・PRレビューは行わない。
