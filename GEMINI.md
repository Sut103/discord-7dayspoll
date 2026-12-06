# GEMINI.md

[CONTRIBUTING.md](CONTRIBUTING.md) および [AGENTS.md](AGENTS.md) を前提とした、Gemini（Antigravity CLI: `agy`）固有の補足。作業前に両文書を確認する。

## モデル階層の対応

Geminiファミリーのモデルのみを使用し、`agy` のモデル一覧に含まれる他社モデルは使用しない。

| 階層 | モデル（`agy` の `--model`） |
|---|---|
| 軽量 | `gemini-4-hydrogen-low` または `gemini-4-hydrogen-medium` |
| 標準 | `gemini-4-neon-high` |
| 高性能・中 | `gemini-4-carbon-medium` |
| 高性能・高 | `gemini-4-carbon-high` |

## ワーカーとしての制約

本リポジトリにおいて Gemini は、リーダーから委任を受けるワーカー（実装・調査・3観点セルフレビュー・文章レビュー）として動作する。

- Gitの書き込み操作（`git add`・`git commit`・`git push`・ブランチ操作等）は行わない。コミットおよびpushは全てリーダーが行う
- GitHub操作（`gh` コマンドの実行、Issue・PR・コメント・ラベルの操作）は行わない
- 外部通信（Webの読み取り・検索、ネットワークアクセスを伴うコマンドの実行）は行わない
- 委任された範囲外のファイル・振る舞いを変更しない。前提に疑義がある場合は変更せず、その旨を報告する
- ユーザー環境全体の設定（`~/.gemini/GEMINI.md` 等の文体・実行環境指定）と本リポジトリの規約が矛盾する場合は、本リポジトリの規約を優先する

## 許可されたコマンド

役割ごとの設定ファイルで許可されたコマンドのみを実行する。ヘッドレス実行（`-p`）では、未許可のコマンド（連結コマンドの一部を含む）は自動的に拒否され、ターンが終了する。外部プログラムの実行やファイル出力を伴うオプション（`-exec`・`-toolexec`・`-vettool`・`--ext-diff`・`--output`）は、設定で拒否する。この拒否は隔離の境界ではなく、誤操作の防止である。

| 役割 | 許可コマンド | ファイル変更 |
|---|---|---|
| 実装（`implement`） | `go build`、`go vet`、`go test`、`gofmt`、`git status`、`git diff`、`git log`、`git show` | 可（委任範囲内・保護パスを除く） |
| 調査（`investigate`） | `git log`、`git show`、`git diff`、`git ls-files` | 禁止 |
| 3観点レビュー（`review`） | `git diff`、`git log`、`git show`、`go test`、`go vet` | 禁止 |
| 文章レビュー（`writing`） | なし | 禁止 |

- `investigate`・`review`・`writing` では、設定ファイルの `deny` によりファイル編集ツール（`write_file(*)`）およびコマンド置換・リダイレクトを拒否する。加えて、実行前後で作業ツリーまたはGitメタデータ（`HEAD`・参照・indexフラグ・`.git/config`・`.git/hooks/`）の状態を比較し、変化があれば `unexpected_changes` または `git_metadata_changed`（指紋取得失敗時は `integrity_check_error`）として失敗と判定する
- `implement` では、実行前後で保護パス（`.claude/`・`.agents/`・`.gemini/`・`.github/`・`AGENTS.md`・`CLAUDE.md`・`GEMINI.md`・`CONTRIBUTING.md`）またはGitメタデータの状態を比較し、変化があれば `protected_path_changed` または `git_metadata_changed`（指紋取得失敗時は `integrity_check_error`）として失敗と判定する
- ラッパーによる状態比較は、`agy` のファイル編集ツールによる変更と誤操作の検知であり、隔離の境界ではない。比較対象は作業ツリーとGitメタデータに限られるため、`review` を含め `go test` の出力オプション等による作業ツリー外への書き込みは検知しない。また、`go test` で実行されるテストコードからは状態比較自体を迂回しうる
- リポジトリ直下で起動されるため、`app/` 配下の検証では、AGENTS.md の検証コマンドの `cd app` を、Goの `-C app` オプションに読み替える（`cd` は未許可）

```bash
go build -C app ./... && go vet -C app ./... && go test -C app -race ./...
```

## 報告形式

- 実装（テスト作成・実装・修正）
  - 変更したファイルと内容の要約
  - 検証コマンド（テスト作成時は失敗確認、実装・修正時は成功確認）の出力要約
  - 自己点検の結果（AGENTS.md「2. 計画と委任」の各項目の可否。`implement` で差分範囲の確認に使用できるコマンドは `git status`・`git diff` に限られる）
  - 委任範囲外で気付いた課題（無ければ「なし」）
- 調査
  - 変更を要するファイル・関数・型（パスと行の目安）
  - 関連する既存テスト
  - 影響が及びうる範囲
  - 仕様に照らした疑問点（無ければ「なし」）
  - コードの全文は含めず、要点に限る
- 3観点セルフレビュー
  - AGENTS.md「セルフレビュー」の指摘形式に従う。指摘が無い場合は「指摘なし」と明記する
- 文章レビュー
  - 観点と出力形式は、リーダーがプロンプトで指定する
