# sevendayspoll Infrastructure

このディレクトリには、Discord 7dayspollをGCP上にデプロイするためのTerraform構成が含まれている。

## 構成概要

### ディレクトリ構造

```
infrastructure/
├── environments/        # 環境別の設定
│   ├── dev/            # 開発環境
│   └── prd/            # 本番環境
└── modules/            # 再利用可能なTerraformモジュール
    ├── api/            # GCP APIの有効化
    ├── compute/        # GCEインスタンス
    ├── deploy/         # GitHub Actionsからのデプロイ用の認証と権限
    ├── iam/            # IAMとサービスアカウント
    ├── network/        # VPCネットワーク
    └── secret_manager/ # Secret Manager
```

### リソース命名規則

すべてのリソースは以下の命名規則に従う:

```
sevendayspoll-{環境名}-{リソース名}
```

例:

- `sevendayspoll-dev-instance`
- `sevendayspoll-prd-network`
- `sevendayspoll-dev-discord-bot-token`

## 前提条件

1. **Terraform**: バージョン1.12以上
2. **Google Cloud SDK**: 認証とプロジェクトの設定
3. **GCSバケット**: Terraformステート用(事前作成が必要)
   - バケット名: `{プロジェクトID}-sevendayspoll-tfstate`
4. **必要な権限**: プロジェクトオーナーまたは必要なIAMロール

## セットアップ手順

### 1. GCP認証の設定

```bash
YOUR_PROJECT_ID=
gcloud auth login
gcloud config set project ${YOUR_PROJECT_ID}
```

### 2. Terraformステート用バケットの作成

バケットがまだ存在しない場合のみ実行
```bash
LOCATION=us-west1
gcloud storage buckets create gs://${YOUR_PROJECT_ID}-sevendayspoll-tfstate --location=${LOCATION} --uniform-bucket-level-access
gcloud storage buckets update gs://${YOUR_PROJECT_ID}-sevendayspoll-tfstate --versioning
```

### 3. 環境設定ファイルの準備

各環境のディレクトリで、`terraform.tfvars.template`を`terraform.tfvars`にコピーして値を設定:

```bash
cd environments/dev
cp terraform.tfvars.template terraform.tfvars
# terraform.tfvarsを以下の形式で編集
```

`terraform.tfvars`の設定例:

```hcl
project_id   = "your-gcp-project-id"
environment  = "dev"
docker_image = "gcr.io/your-project/sevendayspoll:latest"
secret_value_discord_bot_token = "your-discord-bot-token-here"
github_repository_id = "123456789"
```

`github_repository_id`にはGitHubリポジトリの数値IDを設定する(リポジトリ名ではない)。以下で取得できる:

```bash
gh api repos/{オーナー}/{リポジトリ} --jq .id
```

### 4. Terraformの初期化と適用

開発環境の場合
```bash
cd environments/dev
terraform init -backend-config="bucket=${YOUR_PROJECT_ID}-sevendayspoll-tfstate"
terraform plan
terraform apply
```

**重要事項**:

- バケット名はinit時の`-backend-config`で指定
- 環境ごとに異なるバケットを使用することを推奨
- シークレット値は`terraform.tfvars`で管理し、tfstateには平文で保存されません(ハッシュ値のみ)

### 5. シークレット管理

**自動設定(推奨)**:
Terraformが`terraform.tfvars`の値を使用してSecret Managerに自動設定する:

- `null_resource`とlocal-execスクリプトにより実行
- シークレット値は`sensitive = true`属性で保護
- tfstateにはSHA256ハッシュのみ保存(平文は保存されません)

**手動設定(必要時のみ)**:

```bash
# 開発環境
echo -n "YOUR_DISCORD_BOT_TOKEN" | gcloud secrets versions add sevendayspoll-dev-discord-bot-token --data-file=-
```

### 6. GitHub Actionsからの自動デプロイ設定

`.github/workflows/deploy.yml`は、Workload Identity Federationで認証し、配備対象のイメージをインスタンスのメタデータ`deploy-image`に設定したうえで、インスタンスをリセット(停止中の場合は起動)する。起動スクリプトがメタデータのイメージを取得・起動する。

1. `terraform apply`の後、以下の出力の各値をリポジトリ変数(Settings > Secrets and variables > Actions > Variables)として登録する

   ```bash
   terraform output github_actions_variables
   ```

   | 変数 | 用途 |
   |---|---|
   | `GCP_PROJECT_ID` | インスタンスのプロジェクトID |
   | `GCP_WORKLOAD_IDENTITY_PROVIDER` | Workload Identity Providerのリソース名 |
   | `GCP_DEPLOY_SERVICE_ACCOUNT` | デプロイ用サービスアカウントのメールアドレス |
   | `GCE_INSTANCE_NAME` | デプロイ先インスタンス名 |
   | `GCE_INSTANCE_ZONE` | デプロイ先インスタンスのゾーン |

2. Environment `gce-dev`を作成し、Deployment branchesを「Selected branches and tags」として、ブランチ`main`を許可する規則1件のみを登録する。承認者(Required reviewers)は設定しない

変数またはEnvironmentが未設定の場合、およびEnvironmentが上記の要件を満たさない場合(Deployment branchesが無制限・「Protected branches only」である場合、`main`以外やワイルドカードの規則がある場合、承認者がある場合)、`main`へのpush時はデプロイせずに注記を残して正常終了し、手動実行時は失敗する。Environmentは、ジョブから参照されると保護ルールの無い状態で自動作成されるため、未作成の間はデプロイ用のジョブを実行しない。

**運用**:

- 自動デプロイ: `main`へのpushで、イメージのpush後に当該コミットのイメージ(`sha-<短縮SHA>`のタグをダイジェストで固定)を配備する。`main`が既に新しいコミットへ進んでいる場合は、`main`の先頭のコミットのイメージがGHCRに存在すればそれを配備し、存在しなければ先頭のコミットの実行に委ねてスキップする
- 手動での再デプロイ・切り戻し: Actionsの「Deploy to GCE」を`main`から実行し、GHCRにイメージが存在するコミットのSHA(7〜40桁)を指定する
- 配備したコミットとイメージは、実行結果画面の注記とサマリーに記録される
- 配備時は、インスタンスが起動中・停止中等の遷移状態であれば`RUNNING`または`TERMINATED`への収束を待ってからメタデータを更新する。メタデータが既に配備対象のイメージである場合は更新を省略し、リセット(停止中の場合は起動)のみを行う
- メタデータ`deploy-image`はTerraformの差分の対象外である。未設定の場合は`docker_image`のイメージで起動する。削除すると次回の起動から`docker_image`に戻る

```bash
gcloud compute instances remove-metadata sevendayspoll-dev-instance --zone=us-west1-a --keys=deploy-image
```

## インフラストラクチャ詳細

### Compute Engine

- **OS**: Container-Optimized OS
- **マシンタイプ**: e2-micro
- **ディスク**: 10GB標準永続ディスク
- **ネットワーク**: エフェメラル外部IP、インバウンド拒否、アウトバウンド許可
- **起動スクリプト**:
  - Secret Managerから認証情報を安全に取得
  - メタデータ`deploy-image`のイメージ(未設定時は`docker_image`)を使用
  - Dockerコンテナを起動(標準出力を抑制)
  - エラー時は自動的にインスタンスをシャットダウン
  - GCP Logsへのログ出力設定済み

### ネットワーク

- **VPC**: カスタムVPC(`sevendayspoll-{env}-network`)
- **サブネット**: 10.0.1.0/24
- **ファイアウォール**: エグレスのみ許可

### IAM

- **サービスアカウント**: `sevendayspoll-{env}-compute@{project-id}.iam.gserviceaccount.com`
- **権限**:
  - `roles/secretmanager.secretAccessor`
  - `roles/logging.logWriter`
  - `roles/monitoring.metricWriter`
- **デプロイ用サービスアカウント**: `sevendayspoll-{env}-deploy@{project-id}.iam.gserviceaccount.com`
  - Workload Identity Federation経由でのみ借用可能。受け入れるトークンは、数値IDで識別した本リポジトリの`main`ブランチかつデプロイ用Environment(devでは`gce-dev`)のジョブ(push・手動実行)で発行されたものに限る。サービスアカウントの借用を許可するIAMバインディングも、リポジトリID・Environment・`main`を組み合わせた属性で同じ範囲に限定する
  - インスタンス単位のカスタムロール(`compute.instances.get`・`setMetadata`・`reset`・`start`)
  - インスタンスのサービスアカウントに対する`roles/iam.serviceAccountUser`

### Secret Manager

- `sevendayspoll-{env}-discord-bot-token`: Discord Botトークン

## モニタリング

- **ログ**: GCPログエクスプローラで確認可能
- **メトリクス**: Cloud Monitoringで確認可能

## トラブルシューティング

### インスタンスが起動しない場合

1. ログエクスプローラで起動スクリプトのログを確認
2. Secret Managerに値が設定されているか確認
3. サービスアカウントの権限を確認

### Dockerコンテナが起動しない場合

1. イメージのURLが正しいか確認
2. イメージがパブリックアクセス可能か確認
3. 環境変数が正しく渡されているか確認
4. startup.shのログを確認(docker run失敗時は自動シャットダウン)
5. Container-Optimized OSの制約を確認

## 環境の削除

```bash
# 環境を削除する場合(注意:すべてのリソースが削除される)
cd environments/dev  # または prd
terraform destroy
```

## セキュリティ設計

- **シークレット管理**: Secret Managerで暗号化保存
- **tfstate 保護**: シークレット値は平文で保存されず、SHA256ハッシュのみ
- **アクセス制御**: 最小権限の原則でサービスアカウントを設定
- **ネットワーク**: インバウンド通信を完全遮断

## 注意事項

- 本番環境への適用前は必ず`terraform plan`で変更内容を確認
- `terraform.tfvars`はGitにコミットしない(.gitignore設定済み)
- バックエンド設定は`terraform init`時のみ必要
- 定期的に Terraform とプロバイダーのバージョンを更新
