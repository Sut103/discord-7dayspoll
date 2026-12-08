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

- 役割 `implement` は、割り当てられた `git worktree` の枝ブランチ上で、変更箇所の特定、TDDによる `test:` コミットと実装コミットの作成、および提出前の自己点検までを自ら行う。`test:` コミットの省略条件は AGENTS.md「2. 計画と委任」に従う
  - 各コミットのトレーラーには `Worker-Model: <モデル名>` 行を付与する
  - モデル名の表記: `--model` に渡された値から思考量の接尾辞（`-low`・`-medium`・`-high`）を除き、ハイフンを空白に替えて語ごとに先頭を大文字にする（例: `gemini-4-neon-high` → `Gemini 4 Neon`、`gemini-4-carbon-medium` → `Gemini 4 Carbon`、`gemini-4-hydrogen-low` → `Gemini 4 Hydrogen`）
- `implement` では、`git add`・`git commit` 以外のGit書き込み操作（`git push`、`git commit --amend`、`git rebase`、`git reset`、ブランチ・参照の操作、設定の変更、作成者の上書き等）は行わない
- 読み取り専用の役割（`investigate`・`review`・`writing`）では、`git add`・`git commit` を含めGitの書き込み操作を行わない
- GitHub操作（`gh` コマンドの実行、Issue・PR・コメント・ラベルの操作）は行わない
- 外部通信（Webの読み取り・検索、ネットワークアクセスを伴うコマンドの実行）は行わない
- 保護パス（`.claude/`・`.agents/`・`.gemini/`・`.github/`・`AGENTS.md`・`CLAUDE.md`・`GEMINI.md`・`CONTRIBUTING.md`）および委任された範囲外のファイル・振る舞いを変更しない。保護パスの一覧は CLAUDE.md「Geminiワーカーの起動」と同一である。起動された作業ツリーの外のファイルを読み書きしない
- 前提に疑義がある場合や、AGENTS.md「2. 計画と委任」が定めるリーダーへ差し戻すべき判断が生じた場合は、その時点で作業を中断し、作成済みのコミットと未コミットの変更の状況を添えて報告する。設計・実装上の具体が記載されていない場合は、目的・受け入れ条件・制約・スコープ外を満たす範囲で自ら決定して進める
- ユーザー環境全体の設定（`~/.gemini/GEMINI.md` 等の文体・実行環境指定）と本リポジトリの規約が矛盾する場合は、本リポジトリの規約を優先する

## 許可されたコマンド

役割ごとの設定ファイルで許可されたコマンドのみを実行する。ヘッドレス実行（`-p`）では、未許可のコマンドは連結コマンドの一部であっても自動的に拒否され、ターンが終了する。外部プログラムの実行やファイル出力を伴うオプション（`-exec`・`-toolexec`・`-vettool`・`--ext-diff`・`--output`）、許可した `git` サブコマンド以外の派生コマンド（`commit-tree`・`difftool` 等）、および `git commit` の履歴書き換え・作成者上書きオプション（`--am`・`--au`・`--res`・`--reu`・`--ree`・`-c`・`-C`）は設定の `deny` で拒否する。`deny` は誤操作の防止であり、指定形式によってはすり抜けうる。作成者の上書きや委任前のコミットの書き換え等は、ラッパーの事後検査で検知する。

| 役割 | 許可コマンド | ファイル変更・コミット |
|---|---|---|
| 実装（`implement`） | `go build`、`go vet`、`go test`、`gofmt`、`git status`、`git diff`、`git log`、`git show`、`git add`、`git commit` | 可（委任範囲内・保護パスを除く） |
| 調査（`investigate`） | `git log`、`git show`、`git diff`、`git ls-files` | 禁止 |
| 3観点レビュー（`review`） | `git diff`、`git log`、`git show`、`go test`、`go vet` | 禁止 |
| 文章レビュー（`writing`） | なし | 禁止 |

- `implement` では、フック・`fsmonitor`・`commit-graph`・GPG署名・自動GCをラッパーが環境変数で無効化する。このため、`git` に `-c` オプションを付けず、`git add`・`git commit` を直接実行する。許可コマンドは先頭一致で判定されるため、`git -c ...` は拒否される
- `implement` のコミットメッセージは、`git commit -m '<要約>' -m 'Worker-Model: <モデル名>'` のように単一引用符で渡す。コマンド置換や `deny` の誤検知を避けるため、メッセージには `$`・逆引用符（`` ` ``）ならびに `-exec`・`--output`・`--ext-diff` および `git commit` の禁止オプションを含む語を使用しない。また、`deny` の誤検知を避けるため、`(`・`"` 等の記号の直後には `git` を記載しない
- 全役割の実行前後の状態比較において、並列稼働する他ワーカーやリーダーの `git push` による誤判定を防ぐため、以下の変化のみを許容する
  - 起動前から存在する他の追加 `worktree` のローカルブランチが早送りで進むこと。メイン作業ツリーのブランチと `main` は除く。進んだ範囲のコミットにも新規コミットと同じ検査を行う
  - メイン作業ツリーのブランチ（`main` を除く）について、定義済みリモート上の追跡参照（`refs/remotes/<リモート>/<ブランチ>`）が新規作成または早送りで進むこと、および `.git/config` に当該リモートと `refs/heads/<ブランチ>` を指す追跡設定が新規記録されること。起動前に追跡設定がある場合は同一リモートへの追跡参照の更新のみを認める
- 上記以外の参照（`main`・`refs/remotes/origin/main`・タグ等を含む）の作成・削除・変更・巻き戻し、ならびに共通 `.git` 配下の `HEAD`・`config`・`hooks/`・`info/`・`shallow`・`objects/info/`・`worktrees/` およびインデックスの `assume-unchanged`・`skip-worktree` フラグの変更は認めない
- `investigate`・`review`・`writing` では、設定ファイルの `deny` によりファイル編集ツール（`write_file(*)`）およびコマンド置換・リダイレクトを拒否する。加えて、実行前後で自身の作業ツリーとGitメタデータ（自身の `HEAD`・参照・インデックス全体・上記の設定とディレクトリ）を比較する。変化があれば `unexpected_changes` または `git_metadata_changed` として失敗と判定する。状態のハッシュ値の取得に失敗した場合は `integrity_check_error` とする
- `implement` では、自身の `worktree` についてはブランチと `HEAD` が早送りで進むこと、およびコミットに伴うインデックス内容の更新のみを認める。新規コミットは、マージコミットを含まず、Author・Committer が起動前の設定と一致し、保護パスに触れていないことを検査する。自身の作業ツリーの保護パスとGitメタデータは、上記の許容対象を除き、未コミットの状態を含めて変化を認めない。違反時は `protected_path_changed` または `git_metadata_changed` として失敗と判定する。状態のハッシュ値の取得に失敗した場合は `integrity_check_error` とする
- ラッパーによる状態比較は、`agy` のファイル編集ツールによる変更と誤操作の検知であり、隔離の境界ではない。比較対象は自身の作業ツリーと共通のGitメタデータに限られる。並列稼働する他の `worktree` の作業ツリーへの書き込みは、書き込んだ側のラッパーでは検知しない。`review` を含め `go test` の出力オプション等による作業ツリー外への書き込みも検知しない。また、`go test` で実行されるテストコードからは状態比較自体を迂回しうる
- 作業ツリーのルートで起動されるため、`app/` 配下の検証では、AGENTS.md の検証コマンドの `cd app` を、Goの `-C app` オプションに読み替える（`cd` は未許可）

```bash
go build -C app ./... && go vet -C app ./... && go test -C app -race ./...
```

## 報告形式

- 実装・修正（`implement`）
  - コミットSHA（テスト・実装）と変更したファイル・内容の要約
  - 主な設計・実装上の判断とその理由（無ければ「なし」）
  - 検証コマンド（テスト作成時の失敗確認と、実装・修正後の成功確認の両方）の出力要約
  - AGENTS.md「2. 計画と委任」が定める自己点検の各項目の可否。`implement` での差分範囲の確認には `git status`・`git diff`・`git log`・`git show` を使用できる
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
