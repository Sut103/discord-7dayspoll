![7DaysPoll](https://github.com/Sut103/7DaysPoll-for-Discord/assets/18696845/df4b8411-1915-4d1b-81a2-381c2d8e5324)

[English](README.md) | 日本語

# discord-7dayspoll

## 概要

7DaysPoll は、Discord サーバーで日程調整をする Bot です。

<img width="464" height="704" alt="/poll で作成した Discord 標準の投票と、連携したサーバーのイベントの例" src="https://github.com/user-attachments/assets/c053cf6f-0879-42d2-81fe-e8a66b7191c5" />

## 主な機能

- 2〜7日の候補から、都合のよい日を複数選べる投票を作成
- サーバーのイベントを作成し、投票後にいちばん票の多い日へ設定
- 投票した人の人数と名前を表示
- 締め切り前のお知らせと、決まった日程の告知
- 投票の早めの締め切りと、イベントの編集・中止

## サーバーへの招待

[招待リンク](https://discord.com/api/oauth2/authorize?client_id=1200049972129837107&permissions=580550729485376&scope=bot)を開き、サーバーを選んで [Bot の権限](https://sut103.github.io/discord-7dayspoll/ja/#bot-permissions)を許可します。

## 最初の投票の作り方

投票を出したいチャンネルで作ります。何も指定しないと、今日から7日間が候補です。

- **メニューで作る**: どれかのメッセージを長押しか右クリックして、`アプリ` → `投票を作成` を選び、フォームを送信します。
- **コマンドで作る**: `/poll` を送信します。

## ドキュメント

- [ユーザーガイド](https://sut103.github.io/discord-7dayspoll/ja/): 使い方とよくある疑問
- [開発・運用ガイド](DEVELOPMENT.ja.md): 開発環境の構築、テストの実行、Docker でのビルド、セルフホスティング
