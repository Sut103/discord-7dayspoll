![linkedin_banner_image_1](https://github.com/Sut103/7DaysPoll-for-Discord/assets/18696845/df4b8411-1915-4d1b-81a2-381c2d8e5324)

[English](README.md) | 日本語

# discord-7dayspoll

## 概要
7DaysPoll は、複数の日程候補を含む投票を作成してイベントの調整を支援する Discord Bot です。ユーザーは希望する日程に投票でき、全員に都合の良い日時を見つけやすくなります。

指定した日付から始まる 2〜7 日分の候補日で投票を作成でき、重複を除いた投票者数を自動で集計するため、意思決定に役立ちます。

<img width="464" height="704" alt="/poll で作成した Discord 標準の投票と、連携したスケジュールイベントの例" src="https://github.com/user-attachments/assets/c053cf6f-0879-42d2-81fe-e8a66b7191c5" />


## 機能
- 連続する 2〜7 日分の候補日で投票を作成
- 開始日の指定
- 投票へのタイトル設定
- Discord 標準の投票機能による簡単な投票（複数回答可）
- 投票期間の指定（1〜32 日）
- 投票に連携したサーバーのスケジュールイベントを自動作成
- 投票期間の終了前に投票を早期終了
- 投票とイベントの削除（投票終了後は連携したイベントのみ削除）

## 7DaysPoll を Discord サーバーで使う方法

### Bot をサーバーに追加する
次の招待リンクから、Bot を Discord サーバーに追加します。
https://discord.com/api/oauth2/authorize?client_id=1200049972129837107&permissions=580550729485376&scope=bot

### コマンド
Bot は次のスラッシュコマンドに対応しています。

- `/poll` - 今日から 7 日分の投票を、Discord 標準の投票機能で作成します
- `/poll title:[Your Title]` - 任意のタイトルを付けた投票を作成します
- `/poll start-date:MM/DD` - 指定した日付から始まる投票を作成します
- `/poll days:[2-7]` - 指定した日数（2〜7 日）の投票を作成します
- `/poll duration:[1-32]` - 投票を受け付ける日数を設定します（既定値は 3）
- `/poll start-time:HH:MM end-time:HH:MM` - 投票に連携して作成するイベントの、最終候補日における開始時刻と終了時刻を指定します（既定値は開始 00:00、終了 23:59）

パラメーターは必要に応じて組み合わせられます。
- `/poll title:Game Night start-date:05/15 days:5 duration:7` - 「Game Night」というタイトルで、5 月 15 日から 5 日分の候補を持ち、7 日間受け付ける投票を作成します
- `/poll days:3 start-time:19:00 end-time:21:00` - 3 日分の候補を持ち、最終日の 19:00 から 21:00 までのイベントを作成する投票を作成します

`start-time` と `end-time` は、Discord の言語設定に対応するタイムゾーン（例: 日本語の場合は Asia/Tokyo）で解釈します。開始は終了より前にする必要があり、日付をまたぐ指定は受け付けません。不正な時刻を指定した場合は、実行者のみに表示されるメッセージで拒否され、投票は作成されません。

### 投票を早期終了する
投票は、投票期間が終了すると通常どおり締め切られます。それより早く締め切るには、次のいずれかを行います。

- 投票メッセージを右クリック（モバイルでは長押し）し、**Apps → End Poll** を選択する
- `/poll-end message:[link or ID]` を実行する。入力を始めると、現在のチャンネルにあるこの Bot の未終了の投票が候補として表示されるため、貼り付けが必要になることはほとんどありません

投票を終了できるのは、投票を作成したメンバー、または "Manage Messages" 権限を持つメンバーのみです。`/poll-end` で指定できるのは、コマンドを実行したチャンネル内のメッセージのみです。

### 投票またはイベントを削除する
投票と連携したイベントをまとめて削除する、または投票終了後に連携したイベントのみを削除するには、次のいずれかを行います。

- 投票メッセージを右クリック（モバイルでは長押し）し、**Apps → Delete Poll or Event** を選択する
- `/poll-delete message:[link or ID]` を実行する。入力を始めると、現在のチャンネルにある自分が作成した投票（終了済みを含む）が候補として表示されます

投票の終了前は、確認ボタンを押すと、投票メッセージ、連携したスケジュールイベント、およびイベントへのリンクを含むメッセージが削除されます。確認メッセージの表示後に投票が終了していた場合は、確認ボタンを押しても何も削除されません。

投票の終了後は、確認ボタンを押すと、連携したスケジュールイベントとイベントへのリンクを含むメッセージのみが削除され、投票メッセージと投票結果は残ります。終了した投票に連携したイベントが存在しない場合は、何も削除されません。

投票またはイベントを削除できるのは、投票を作成したメンバーのみです。投票の終了とは異なり、"Manage Messages" 権限があっても他のメンバーの投票やイベントは削除できません。`/poll-delete` で指定できるのは、コマンドを実行したチャンネル内のメッセージのみです。

## 開発環境

### 前提条件
- [Visual Studio Code](https://code.visualstudio.com/)
- [Docker](https://www.docker.com/)
- [VS Code Remote - Containers extension](https://marketplace.visualstudio.com/items?itemName=ms-vscode-remote.remote-containers)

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

3. プロジェクトを VS Code で開きます。開いたらコマンドパレットを開き、"Remote-Containers: Reopen in Container" を選択して、プロジェクトをコンテナー内で開き直します。

4. コンテナー内で、Bot を実行できます。
   ```
   cd app
   go run .
   ```

## テストの実行

テストスイートをローカルで実行します。

```bash
cd app
go build -v ./...
go test ./...
```

CI では、すべてのプルリクエストおよび `main` へのすべての push で、ビルドとテストが自動実行されます。追加の検査として、CI のテストステップでは `-race` を付与します（`.github/workflows/test.yml` を参照）。

## Docker でのビルド

Docker イメージをビルドします。

```bash
docker build -t discord-7dayspoll .
```

イメージ内のバイナリは amd64 アーキテクチャ向けにビルドされます（`Dockerfile` の `GOARCH=amd64`）。このため、イメージは amd64 のホストで動作します。

## セルフホスティング

### Docker を使用する場合

1. Discord Bot のトークンを記載した `.env` ファイルを作成します。
   ```
   DISCORD_BOT_TOKEN=your_discord_bot_token_here
   ```

2. Docker コンテナーを実行します。
   ```bash
   docker run --env-file .env discord-7dayspoll
   ```

### 手動でデプロイする場合

1. Go 1.27.4 以降がインストールされていることを確認します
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
