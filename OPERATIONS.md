# プラン別の運用モデル

TiDB Cloud を Terraform で運用するときの、プランごとの実践的な構成をまとめた文書です。各リソースの制限は [RESOURCES.md](RESOURCES.md) を参照してください。

コードは要点だけの例です。プロバイダの動作は擬似サーバーでのテストによるもので、実際の TiDB Cloud では確認していません。数値は出発点として扱い、負荷と予算に合わせて調整してください。

## 考え方

TiDB Cloud の運用に必要なものの全てに API があるわけではありません。そこで、作業を 3 つに分けます。

- Terraform で宣言する
  - データベース、容量と費用の上限、接続元の制限、変更フィード、権限
- コンソールで一度だけ設定し、手順書に残す
  - 組み込みのアラートと通知先、予算、Dedicated と v1beta2 のインスタンスの自動バックアップ
- CI の定期実行で確かめる
  - 設定の差分、費用

プランによる違いは次のとおりです。

| | Starter | Essential | Premium | Dedicated |
| --- | --- | --- | --- | --- |
| 主なリソース | `serverless_cluster` | `tidb`、旧版は `serverless_cluster` | `tidb` | `dedicated_cluster` |
| 費用の歯止め | `spending_limit` | `max_rcu` | `max_rcu` | ノード数 |
| 予算のアラート | 上限に連動して自動作成 | コンソール | コンソール | コンソール |
| 性能のアラート | なし | コンソール | コンソール | コンソール、外部連携 |
| 自動バックアップの設定 | 宣言できる（有料のみ） | 旧版は宣言できる | コンソール | コンソール |
| 手動バックアップ | なし | `tidb_backup`（旧版はなし） | `tidb_backup` | `v1beta_backup` |
| 一時停止 | なし | なし | API なし | アクション |

Essential の「旧版」は TiDB v8.5.3 以前のインスタンスです。`CLOUD.202603.x` 以降は `tidb` で管理します。

## 全プランに共通すること

### 誤って消さない

リージョンなどを変えると、データベースは作り直されます。本番のデータベースには、必ず `prevent_destroy` を付けてください。置換や削除を含む計画がエラーになります。以降の例でも、本番向けのものには付けています。

`prevent_destroy` は、リソースのブロックごと消した場合には効きません。計画のレビューと併用してください。

### 予算を設定する

費用のアラートは、コンソールの [Budgets](https://docs.pingcap.com/tidbcloud/tidb-cloud-budget/) で設定します。組織全体か 1 つのプロジェクトを対象に、月額の予算を 5 つまで作れます。既定では、予算の 75%、90%、100% を超えたときに、組織のオーナーと請求の管理者にメールが届きます。API がないので、金額と対象を手順書に残してください。

### 定期的に差分を確かめる

コンソールでの変更や、外部で起きた変化は、計画の差分として現れます。CI で毎日次のコマンドを実行し、終了コードが 2 なら差分あり、1 なら失敗として通知します。

```bash
terraform plan -detailed-exitcode
```

費用も同じ実行で確かめられます。次の例では、当月の請求が 500 ドルを超えると計画が失敗します。`check` ブロックは警告を出すだけで終了コードが変わらないため、`postcondition` を使います。請求の値がどの頻度で更新されるかは API 仕様に書かれていないので、即時の検知には使えません。

```terraform
data "tidbcloudext_billing_bill" "current" {
  billed_month = formatdate("YYYY-MM", plantimestamp())

  lifecycle {
    postcondition {
      condition     = tonumber(self.overview.total_cost) < 50000 # 米セント
      error_message = "当月の請求が 500 ドルを超えています。"
    }
  }
}
```

この確認は、データベースを管理する構成とは分けておきます。同じ構成に入れると、費用を超過している間、復旧のための適用もできなくなります。

## Starter: 開発環境と小規模なサービス

Starter は、費用の上限を決めて使い、止まっても困らない用途に向いています。性能のアラートがないため、異常はアプリケーション側で検知します。

```terraform
resource "tidbcloudext_serverless_cluster" "starter" {
  display_name = "app-development"
  region = {
    name = "regions/aws-ap-northeast-1"
  }
  spending_limit = {
    monthly = 2000 # 米セント
  }
  automated_backup_policy = {
    start_time     = "18:00" # UTC
    retention_days = 7
  }
}

resource "tidbcloudext_serverless_branch" "feature" {
  cluster_id   = tidbcloudext_serverless_cluster.starter.cluster_id
  display_name = "feature"
}
```

費用は `spending_limit` で抑えます。0 より大きい値にすると、TiDB Cloud が上限に連動する予算を自動で作り、75%、90%、100% で通知します。

[上限に達すると](https://docs.pingcap.com/tidbcloud/manage-serverless-spend-limit/)新しい接続は拒否され、既存の接続は速度を制限されます。サービスで使うなら、90% の通知を受けてから上限を上げる時間を確保できる金額にします。引き上げは `monthly` を変えて適用するだけです。

[バックアップ](https://docs.pingcap.com/tidbcloud/backup-and-restore-serverless/)は毎日自動で取られます。無料のインスタンスでは保持が 1 日で変更できませんが、上限を設定したインスタンスでは 1 日から 30 日の間で指定できます。復元はコンソールから新しいインスタンスに対して行い、`terraform import` で取り込みます。削除したインスタンスを戻す手段はないので、消えて困るデータがあるなら `serverless_export` で定期的に書き出します。

ブランチは、機能の開発や CI での試験に使えます。試験のたびにアクションの `serverless_branch_reset` で親の状態に戻すと、作り直すより手軽です。

## Essential: 一般的な本番サービス

Essential では、容量の上限を `max_rcu` で決め、組み込みのアラートで監視します。

```terraform
resource "tidbcloudext_tidb" "essential" {
  display_name             = "app-production"
  region_id                = "aws-ap-northeast-1"
  service_plan             = "Essential_V2"
  max_rcu                  = 20000
  root_password_wo         = var.root_password
  root_password_wo_version = 1

  lifecycle {
    prevent_destroy = true
  }
}

resource "tidbcloudext_tidb_backup" "before_migration" {
  tidb_id             = tidbcloudext_tidb.essential.tidb_id
  name                = "before-migration"
  wait_for_completion = true
}

variable "root_password" {
  type      = string
  sensitive = true
  ephemeral = true
}
```

`max_rcu` を指定すると、性能と費用の両方に上限ができます。指定しなければ容量は負荷に合わせて伸びるので、予算の設定が欠かせません。

コンソールでは、[組み込みのアラート](https://docs.pingcap.com/tidbcloud/monitor-built-in-alerting/)を購読します。まず有効にしたいのは次のものです。

- RU が `max_rcu` の 80% を超えた
  - 上限を上げる合図です。`max_rcu` を変えて適用します。
- リクエストのエラー率が 10% を超えた
- P99 の応答時間が 200 ミリ秒を超えた
  - しきい値は、普段の値に合わせて変えます。
- 変更フィードの遅延が 600 秒を超えた、状態が `FAILED` か `WARNING` になった

バックアップは毎日自動で取られ、既定では 14 日間保持されます。時刻と保持する日数はコンソールで設定します。スキーマの変更など戻しにくい作業の前には、`tidb_backup` で手動のバックアップを取ります。手動のバックアップは消すまで残り、費用がかかります。リソースを削除するとバックアップも消えるので、復元が不要になってから削除してください。

TiDB v8.5.3 以前のインスタンスは `serverless_cluster` で管理し、`auto_scaling` で容量を、`automated_backup_policy` で自動バックアップを宣言します。

## Premium: 停止が許されないサービス

Premium では、下限の容量を `baseline_rcu` で確保し、急な負荷には自動の拡張で応じます。

```terraform
resource "tidbcloudext_tidb" "premium" {
  display_name             = "core-production"
  region_id                = "aws-ap-northeast-1"
  service_plan             = "Premium"
  baseline_rcu             = 5000
  root_password_wo         = var.root_password
  root_password_wo_version = 1

  lifecycle {
    prevent_destroy = true
  }
}

resource "tidbcloudext_tidb_changefeed" "archive" {
  tidb_id             = tidbcloudext_tidb.premium.tidb_id
  name                = "archive"
  changefeed_capacity = data.tidbcloudext_tidb_changefeed_ccus.all.ccus[0].name
  downstream_type     = "S3"
  table_config        = { mode = "IGNORE_NOT_SUPPORT_TABLE", filter_rules = ["app.*"] }
  start_position      = { mode = "FROM_NOW" }
  s3 = {
    endpoint = {
      s3_uri               = "s3://example-archive/app/"
      auth_type            = "S3_AUTH_TYPE_ASSUME_ROLE"
      iam_assumed_role_arn = "arn:aws:iam::123456789012:role/tidb-changefeed"
    }
    data_format = { protocol = "PROTOCOL_CANAL_JSON", date_separator = "DAY" }
  }
}

data "tidbcloudext_tidb_changefeed_ccus" "all" {}
```

`baseline_rcu` は下限であって上限ではなく、使わなくても下限の分は課金されます。費用の歯止めは予算のアラートになります。どうしても上限が必要なら `max_rcu` に切り替えられますが、急な負荷で性能が頭打ちになります。

アラートは Essential と同じものに加えて、次のものが使えます。

- RCU の消費が 100,000 を超えた
  - 費用の急増に気付くために、普段の最大値に合わせてしきい値を下げておきます。
- QPS が 80% 下がった
  - アプリケーション側の障害にも気付けます。
- 1 分間に 20 件を超える SQL が、256、512、4,096 ミリ秒のいずれかより遅かった

[自動バックアップ](https://docs.pingcap.com/tidbcloud/backup-and-restore-premium/)はコンソールで方式を選びます。標準の方式では、過去 7 日間の任意の時点への復元と、33 日間の日次バックアップが使えます。保持する期間を短くすると、期間を過ぎたバックアップは消えて戻せません。

復元すると、必ず新しいインスタンスができます。障害のときに慌てないよう、手順を先に用意しておきます。次のように復元したインスタンスを別のリソースとして追加し、確認してからアプリケーションの接続先を切り替えます。元のリソースを書き換えないので、調査のために残しておけます。

```terraform
resource "tidbcloudext_tidb" "recovered" {
  display_name = "core-recovered"
  region_id    = "aws-ap-northeast-1"
  service_plan = "Premium"
  restore = {
    restore_mode   = "PITR"
    source_tidb_id = tidbcloudext_tidb.premium.tidb_id
    point_in_time  = "2026-01-02T03:04:05Z"
  }
}
```

年に何度かは、この手順で復元できることを確かめてください。確認が終わったら、リソースを削除します。

## Dedicated: 構成と監視を自分で決めるサービス

Dedicated は、ノードの構成を決め、メトリクスを外部の監視サービスに渡せる唯一のプランです。監視とアラートまで含めて宣言できます。次の例では Datadog を使います。Datadog のプロバイダの設定は省いています。

```terraform
resource "tidbcloudext_dedicated_cluster" "production" {
  display_name             = "analytics-production"
  region_id                = "aws-ap-northeast-1"
  root_password_wo         = var.root_password
  root_password_wo_version = 1
  tidb_node_setting = {
    node_spec_key    = "8C16G"
    tidb_node_groups = [{ node_count = 2 }]
  }
  tikv_node_setting = {
    node_spec_key   = "8C32G"
    node_count      = 3
    storage_size_gi = 500
    storage_type    = "Standard"
  }

  lifecycle {
    prevent_destroy = true
  }
}

resource "tidbcloudext_dedicated_integration" "monitoring" {
  cluster_id = tidbcloudext_dedicated_cluster.production.cluster_id
  type       = "DATADOG"
  datadog = {
    api_key_wo         = var.datadog_api_key
    api_key_wo_version = 1
    site               = "US1"
  }
}

resource "datadog_monitor" "tikv_storage" {
  name    = "TiKV のストレージ使用率"
  type    = "metric alert"
  message = "ストレージを拡張してください。 @slack-database"
  query   = <<-EOT
    max(last_10m):
      (max:tidb_cloud.node_storage_capacity_bytes{cluster_name:analytics-production,component:tikv} by {instance}
      - min:tidb_cloud.node_storage_available_bytes{cluster_name:analytics-production,component:tikv} by {instance})
      / max:tidb_cloud.node_storage_capacity_bytes{cluster_name:analytics-production,component:tikv} by {instance}
      > 0.8
  EOT
}

variable "datadog_api_key" {
  type      = string
  sensitive = true
  ephemeral = true
}
```

[Datadog に送られるメトリクス](https://docs.pingcap.com/tidbcloud/monitor-datadog-integration/)のうち、最初に見張りたいのはノードの CPU、メモリ、ストレージです。ストレージの使用率は、上の例のように容量と空きから計算します。`node_storage_used_bytes` は論理的なデータの量で、ディスクの使用量とは異なります。組み込みのアラートの基準は、CPU とストレージが 80%、メモリが 70% です。TiKV のストレージが 80% を超えると、応答の遅れや書き込みの失敗が起き得るので、余裕をもって `storage_size_gi` か `node_count` を増やします。

連携は、クラスタの作成中や停止中には使えません。外部の監視が止まっても気付けるように、組み込みのアラートも購読しておくと安心です。

[自動バックアップ](https://docs.pingcap.com/tidbcloud/backup-and-restore/)は既定で有効です。任意の時点への復元も、コンソールで有効にしておきます。手動のバックアップには `v1beta_backup`、復元には `v1beta_restore` を使います。

検証用のクラスタは、使わない間[一時停止](https://docs.pingcap.com/tidbcloud/pause-or-resume-tidb-cluster/)すると、ノードの計算資源の費用がかかりません。CI の定期実行から次のように呼び出します。

```terraform
action "tidbcloudext_dedicated_cluster_pause" "nightly" {
  config {
    cluster_id = "1234567890"
  }
}
```

```bash
terraform apply -auto-approve -invoke=action.tidbcloudext_dedicated_cluster_pause.nightly
```

一時停止には、次の制約があります。

- 変更フィードがある間と、任意の時点への復元を有効にしている間は停止できない
- 2024 年 11 月 12 日より後に作られた組織では、7 日で自動的に再開する
- 停止している間は、監視の情報も自動バックアップも止まる

## 導入するときの確認項目

- Terraform
  - state を暗号化し、アクセスできる人を限っている
  - 本番のデータベースに `prevent_destroy` を付けている
  - パスワードを `_wo` の引数で渡している
  - 差分の確認を定期実行し、失敗が通知される
- コンソール
  - 組織かプロジェクトの予算を作成した
  - Essential、Premium、Dedicated で組み込みのアラートを購読した
  - 自動バックアップの保持期間を確認した
- 体制
  - アラートの受け取り手と、容量を上げてよい範囲を決めている
  - 復元の手順を一度試している
