[English](DEVELOPMENT.md) | 日本語

# 開発・運用ガイド

Bot の概要は [README.ja.md](README.ja.md)、使い方は[ユーザーガイド](https://sut103.github.io/discord-7dayspoll/ja/)を参照してください。

## 開発環境

### 前提条件

- [Visual Studio Code](https://code.visualstudio.com/)
- [Docker](https://www.docker.com/)
- [Dev Containers extension](https://marketplace.visualstudio.com/items?itemName=ms-vscode-remote.remote-containers)

### 開発環境のセットアップ

1. リポジトリをクローンします。
   ```
   git clone https://github.com/Sut103/discord-7dayspoll.git
   cd discord-7dayspoll
   ```

2. ルートディレクトリに、Discord Bot のトークンを記載した `.env` ファイルを作成します。
   ```
   DISCORD_BOT_TOKEN=your_discord_bot_token_here
   ```

3. プロジェクトを VS Code で開きます。開いたらコマンドパレットを開き、"Dev Containers: Reopen in Container" を選択して、プロジェクトをコンテナー内で開き直します。

4. コンテナー内で、Bot を実行できます。
   ```
   cd app
   go run .
   ```

## テストの実行

ローカルでビルド、静的解析、テストを実行します。開発時のテスト方針は [CONTRIBUTING.md](CONTRIBUTING.md) を参照してください。

```bash
cd app
go build ./...
go vet ./...
go test -race ./...
```

CI では、すべてのプルリクエストと `main` へのすべての push で、ビルドと `-race` を付けたテストが自動実行されます。詳細は [`.github/workflows/test.yml`](.github/workflows/test.yml) を参照してください。

## Docker でのビルド

Docker イメージをビルドします。

```bash
docker build -t discord-7dayspoll .
```

イメージ内のバイナリは [Dockerfile](Dockerfile) の `GOARCH=amd64` により amd64 アーキテクチャ向けにビルドされるため、イメージは amd64 のホストで動作します。

## セルフホスティング

### Docker を使用する場合

先に[イメージをビルド](#docker-でのビルド)します。

1. Discord Bot のトークンを記載した `.env` ファイルを作成します。
   ```
   DISCORD_BOT_TOKEN=your_discord_bot_token_here
   ```

2. Docker コンテナーを実行します。
   ```bash
   docker run --env-file .env discord-7dayspoll
   ```

### 手動でデプロイする場合

1. Go 1.27.4 以降がインストールされていることを確認します。
2. リポジトリをクローンします。
   ```bash
   git clone https://github.com/Sut103/discord-7dayspoll.git
   cd discord-7dayspoll/app
   ```

3. Discord Bot のトークンを設定します。
   ```bash
   export DISCORD_BOT_TOKEN=your_discord_bot_token_here
   ```

4. アプリケーションを実行します。
   ```bash
   go run .
   ```

## インフラ

GCP 上に Terraform で環境を構築・運用する手順は、[infra/README.md](infra/README.md) を参照してください。
