# Terraform Provider for TiDB Cloud (unofficial)

[TiDB Cloud API](https://docs.pingcap.com/api/tidb-cloud-api-overview/) の全オペレーションを Terraform から扱うための、非公式のプロバイダです。PingCAP とは関係ありません。

- 何を宣言でき、どのような制限があるかは [RESOURCES.md](RESOURCES.md) にまとめています。
- プラン別の監視、費用の管理、バックアップの構成例は [OPERATIONS.md](OPERATIONS.md) にあります。
- リソース、データソース、アクション、エフェメラルリソースの一覧と引数は [docs/](docs/index.md) にあります。
- スキーマは PingCAP が公開する OpenAPI 仕様から導出しているため、属性名と構造は API にほぼ一致します。

> [!WARNING]
> TiDB Cloud API はベータ版です。また、このプロバイダのテストは API 仕様に基づく擬似サーバーに対するもので、実環境では検証していません。本番環境で使う前に、検証用の組織やプロジェクトで動作を確認してください。

## 対応範囲

| API | 対象 | 名前の接頭辞 |
| --- | --- | --- |
| [v1beta2](https://docs.pingcap.com/tidbcloud/api/v1beta2/) | Premium、Essential（`CLOUD.202603.x` 以降） | `tidbcloudext_tidb` |
| [v1beta1 Starter / Essential](https://docs.pingcap.com/tidbcloud/api/v1beta1/serverless/) | Starter、Essential（v8.5.3 以前） | `tidbcloudext_serverless_` |
| [v1beta1 Dedicated](https://docs.pingcap.com/tidbcloud/api/v1beta1/dedicated/) | Dedicated | `tidbcloudext_dedicated_` |
| [v1beta1 IAM](https://docs.pingcap.com/tidbcloud/api/v1beta1/iam/) | API キー、メンバー、監査ログ | `tidbcloudext_api_key`、`tidbcloudext_member`、`tidbcloudext_audit_logs` |
| [v1beta1 Data Service](https://docs.pingcap.com/tidbcloud/api/v1beta1/dataservice/) | Data App | `tidbcloudext_data_app` |
| [v1beta1 Billing](https://docs.pingcap.com/tidbcloud/api/v1beta1/billing/) | 請求、Cost Explorer | `tidbcloudext_billing_` |
| [v1beta1 MSP](https://docs.pingcap.com/tidbcloud/api/v1beta1/msp/)（非推奨） | MSP の請求と顧客 | `tidbcloudext_msp_` |
| [v1beta](https://docs.pingcap.com/tidbcloud/api/v1beta/) | プロジェクト、旧 API のクラスタ | `tidbcloudext_project`、`tidbcloudext_v1beta_` |

API のオペレーションは次のように対応付けています。

- 作成・取得・更新・削除ができるものはリソース
- 取得できるものは全てデータソース
- 一時停止、再開、リセット、キャンセルなどの操作は[アクション](https://developer.hashicorp.com/terraform/language/invoke-actions)
- 保存する必要のない一時的な値はエフェメラルリソース

## 使い方

> [!IMPORTANT]
> Terraform Registry には登録していません。先に取得元を設定してください。設定は[配布ページ](https://7474.github.io/terraform-provider-tidbcloudext/)からコピーできます。詳しい手順は [INSTALL.md](INSTALL.md) にあります。

```terraform
terraform {
  required_providers {
    tidbcloudext = {
      source = "7474/tidbcloudext"
    }
  }
}

provider "tidbcloudext" {}

resource "tidbcloudext_serverless_cluster" "example" {
  display_name = "example"
  region = {
    name = "regions/aws-us-east-1"
  }
}
```

[API キー](https://tidbcloud.com/org-settings/api-keys)は環境変数で渡します。

```bash
export TIDBCLOUD_PUBLIC_KEY=...
export TIDBCLOUD_PRIVATE_KEY=...
```

> [!NOTE]
> TiDB Cloud の「public key」と「private key」は、暗号の鍵ペアではありません。実質的には Digest 認証のユーザー名とパスワードです。

必要な Terraform のバージョン

- 基本機能: 1.10 以降でテスト
- 書き込み専用引数（`root_password_wo` など）: 1.11 以降
- `identity` によるインポート: 1.12 以降
- アクション: 1.14 以降

## 知っておくべき挙動

- シークレット
  - 入力のシークレットには、state に保存されない書き込み専用の引数（`*_wo`）があります。値を変えたら `*_wo_version` も変えてください。
  - `tidbcloudext_api_key` と `tidbcloudext_data_app_api_key` が発行する鍵は state に保存されます。
  - データソースは、パスワードや鍵などのシークレットを返しません。例外は `tidbcloudext_dedicated_integrations` の、Prometheus 用の読み取り専用キーです。
  - 注意が必要なリソースは[ドキュメントの冒頭](docs/index.md)に一覧があり、各ページの概要と属性にも警告があります。
- 変更できない属性
  - API で変更できない属性を変えると、リソースは置き換えられます。計画の `forces replacement` を確認してください。
  - データを失ってまで置き換える価値のない属性（ラベルなど）は、置き換えずに計画時のエラーにします。
- インポート、エクスポート、リストア、デプロイ
  - これらのリソースは実行したタスクの記録です。引数を変えると新しいタスクが始まります。
  - 完了を待つには `wait_for_completion = true` を指定します。
- API に削除オペレーションがないもの（プロジェクトなど）
  - `destroy` しても TiDB Cloud には残り、警告が表示されます。

## 類似のプロバイダ

2027-01-01 時点の調査結果です。

- [tidbcloud/tidbcloud](https://registry.terraform.io/providers/tidbcloud/tidbcloud/latest)
  - PingCAP 公式のプロバイダです。
- [mf-troy/tidb](https://registry.terraform.io/providers/mf-troy/tidb/latest)
  - SQL 接続でデータベース、ユーザー、権限を管理します。TiDB Cloud API は扱わないため、このプロバイダと併用できます。

公式以外に TiDB Cloud API を扱う公開プロバイダは、公式のフォークを除いて見つかりませんでした。

## 開発

[CONTRIBUTING.md](CONTRIBUTING.md) を参照してください。

## ライセンス

[Mozilla Public License 2.0](LICENSE) です。無保証で提供し、利用によって生じた損害の責任は負いません。

`internal/apispec/specs` の API 仕様と、そこから生成した説明文は、PingCAP が公開している [TiDB Cloud API のドキュメント](https://docs.pingcap.com/api/tidb-cloud-api-overview/)に由来します。
