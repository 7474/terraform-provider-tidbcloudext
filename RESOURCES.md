# 宣言できるリソースとデータ

このプロバイダで何を宣言でき、どのような制限があるかを、全体を通して読めるようにまとめた文書です。引数の一覧は [docs/](docs/index.md) を参照してください。

プロバイダが対象とするのは、PingCAP が公開している [TiDB Cloud API](https://docs.pingcap.com/api/tidb-cloud-api-overview/) のオペレーションです。したがって、API にない機能は宣言できません。以下に挙げる制限の多くも、API に更新や削除のオペレーションがないことに由来します。

リソースなどの名前は、先頭の `tidbcloudext_` を省いて書きます。

## 属性を変更したときに起きること

リソースの属性を変更すると、属性によって 3 通りの結果になります。

1 つ目は、その場での更新です。API に更新のオペレーションがある属性は、リソースを保ったまま変更されます。

2 つ目は、置換です。API で変更できない属性を変えると、Terraform はリソースを削除して作り直します。データベースでこれが起きると、**中のデータも失われます**。計画に `forces replacement` と表示されるので、適用する前に必ず確認してください。

3 つ目は、計画時のエラーです。ラベルのように、データを失ってまで作り直す価値のない属性は、置換せずに計画の段階で止めます。それでも作り直したいときは、Terraform の `-replace` オプションを使います。

## データベース本体

データベース本体のリソースは 4 つあり、TiDB Cloud のプランと TiDB のバージョンによって使い分けます。

`tidb` は、Premium と、バージョンが `CLOUD.202603.x` 以降の Essential を管理します。名前、容量、root パスワードはその場で変更できます。リージョン、プラン、二重暗号化の設定を変えると置換されます。ラベル、アノテーション、タグは作成後に変更できず、計画時のエラーになります。容量は `baseline_rcu` と `max_rcu` のどちらか一方で指定します。前者は下限を保証する Elastic Mode、後者は上限を決める Limited Mode です。作成時に `restore` を書くと、バックアップから復元したインスタンスになります。作成後に `restore` を取り除いても何も起きませんが、値を書き換えると置換されます。

`serverless_cluster` は、Starter と、TiDB v8.5.3 以前の Essential を管理します。`auto_scaling` を書くと Essential、書かなければ Starter になり、Starter の費用の上限である `spending_limit` とは同時に指定できません。名前、容量、自動バックアップ、公開エンドポイント、ラベルはその場で変更できます。リージョン、暗号化、可用性の設定を変えると置換されます。root パスワードを変更する API がないため、作成後の変更は計画時のエラーになります。

`dedicated_cluster` は Dedicated クラスタを管理します。作成する前に、TiDB Cloud のコンソールでプロジェクトの CIDR を設定しておく必要があります。名前、TiDB・TiKV・TiFlash の各ノードの構成、root パスワードはその場で変更できます。リージョンとポートを変えると置換され、ラベルとノードグループの表示名は計画時のエラーになります。管理できるのは既定の TiDB ノードグループだけで、別の手段で追加したグループには触れません。TiFlash を取り除くには、設定を消すのではなく `node_count` を `0` にします。

`v1beta_cluster` は、旧 API でクラスタを管理するためのものです。ノードの構成と一時停止だけをその場で変更でき、名前、種別、クラウド、リージョン、ポート、プロジェクトを変えると置換されます。root パスワードと IP アクセスリストは計画時のエラーになります。新しく作るクラスタには、前の 3 つを使ってください。

## データベースに付随するもの

`serverless_branch` は、Starter と Essential のブランチです。更新の API がないため、どの属性を変えても置換されます。親の状態に戻すだけなら、置換ではなくアクションの `serverless_branch_reset` を使います。

`dedicated_changefeed` と `tidb_changefeed` は、Kafka や MySQL、オブジェクトストレージへ変更を流す変更フィードです。容量、接続先の設定、対象のテーブルはその場で変更できます。ただし、API は停止中の変更フィードの設定しか変更できないため、プロバイダは稼働中の変更フィードをいったん止め、変更してから再開します。その間、複製は止まります。もともと停止していた変更フィードは、停止したままにします。名前、接続先の種別、ネットワーク、開始位置を変えると置換されます。

`dedicated_private_endpoint_connection` と `v1beta_private_endpoint` は、プライベートエンドポイントの接続です。どちらも、属性を変えると置換されます。旧 API では、先に `v1beta_private_endpoint_service` でサービスを作ります。このサービスは API で削除できません。

`dedicated_integration` は、Datadog、New Relic、Prometheus へのメトリクスの連携です。更新の API がないため、API キーを変える場合も置換になります。

`tidb_backup` と `v1beta_backup` は、手動のバックアップです。リソースを削除すると、**バックアップそのものも削除されます**。残しておきたいバックアップを Terraform で作る場合は、この点に注意してください。

## 監視とアラート

TiDB Cloud のアラートは、このプロバイダでは設定できません。[組み込みのアラート](https://docs.pingcap.com/tidbcloud/monitor-built-in-alerting/)のルールと通知先を扱うオペレーションが、公開されている API 仕様にないためです。コンソールで設定してください。

宣言できるのは、メトリクスを外部の監視サービスに渡すところまでです。Dedicated では、前述の `dedicated_integration` で Datadog、New Relic、Prometheus と連携し、アラートは連携先のプロバイダで宣言します。Prometheus を選ぶと、メトリクスを問い合わせる URL の `query_endpoint` と、認証に使う `key` が返ります。

Starter、Essential、Premium には、連携を設定する API がありません。

費用のアラートは、[Budgets](https://docs.pingcap.com/tidbcloud/tidb-cloud-budget/) という別の機能です。`serverless_cluster` に 0 より大きい `spending_limit` を書くと、TiDB Cloud が上限に連動する予算を自動で作り、75%、90%、100% で通知します。組織やプロジェクトを対象にした予算には API がなく、コンソールで作成します。

状態だけなら、プランを問わずデータソースから取得できます。ただし、データソースは Terraform を実行したときにしか読まれないので、常時の監視の代わりにはなりません。

プランごとの具体的な構成は [OPERATIONS.md](OPERATIONS.md) にまとめています。

## 一度きりの処理

インポート、エクスポート、リストア、デプロイのリソースは、オブジェクトではなく実行した処理の記録を表します。引数を変えると、**処理がもう一度実行されます**。一方、API が返す値が設定と違っていても、それを理由に再実行されることはありません。

データの出し入れには `serverless_import`、`dedicated_import`、`serverless_export` を、旧 API のバックアップからの復元には `v1beta_restore` を使います。既定では処理を開始した時点で適用が終わるので、完了を待つには `wait_for_completion = true` を指定します。指定すると、処理が失敗したときに適用もエラーになります。手動のバックアップの `tidb_backup` と `v1beta_backup` も同じです。

`data_app_deployment` は、Data App のデプロイです。こちらは常に完了を待ちます。エンドポイントの変更に合わせて再デプロイするには、`triggers` に変更を検知したい値を入れておきます。

これらのリソースを削除しても、取り込んだデータや復元したクラスタは残ります。実行中のインポートとエクスポートはキャンセルされます。

## 組織とプロジェクト

`project` はプロジェクトを作成します。API には更新も削除もありません。名前を変えると**別のプロジェクトがもう 1 つ増え**、リソースを削除しても TiDB Cloud にはプロジェクトが残ります。このように API で削除できないものは、Terraform の state から消えるだけで、そのことが警告として表示されます。プロジェクトに AWS の暗号鍵を設定する `project_aws_cmek` と、前述の `v1beta_private_endpoint_service` も同様です。

`api_key` は TiDB Cloud の API キーです。名前、権限、所属するプロジェクトをその場で変更できます。発行された秘密鍵は state に保存されます。

`member` は組織のメンバーです。作成すると招待メールが送られ、削除すると組織から外れます。権限はその場で変更できます。メールアドレスを変えると置換され、元のメンバーが外れて新しいアドレスに招待が送られます。

## Data Service

`data_app` は、データベースを HTTPS で公開する Data App です。名前、説明、バージョン、接続するクラスタをその場で変更でき、種別とプロジェクトを変えると置換されます。クラスタの接続は、`data_app` の `cluster_ids` でも、独立したリソースの `data_app_data_source` でも宣言できます。両方を使うと互いの変更を打ち消し合うので、どちらか一方に決めてください。

`data_app_endpoint` はエンドポイント、`data_app_api_key` はエンドポイントを呼び出すための鍵です。どちらも、所属する Data App 以外の属性をその場で変更できます。公開中のエンドポイントの削除は、API が受け付けません。鍵の秘密の部分は state に保存されます。

`data_app_system_endpoint_config` と `data_app_chat2query_settings` は、Data App に元からある設定を変更するものです。リソースを削除しても、設定は元に戻らず、最後の状態のまま残ります。

## データソース

API で取得できるものには、全てデータソースがあります。一覧を返すものは、複数のページに分かれていても全件を取得します。

プランを問わず最初に使うのは、プロジェクトの一覧を返す `projects` でしょう。`project_aws_cmek` は、プロジェクトの暗号鍵の設定を返します。

Premium と新しい Essential については、インスタンスの `tidbs` と `tidb`、作成できるリージョンの `tidb_regions`、接続に使う CA 証明書の URL の `tidb_ca_certificate` があります。`tidb_cloud_provider_info` は、自分のクラウドのリソースへのアクセスを許可するときに必要な、TiDB Cloud 側のアカウントを返します。バックアップは、インスタンスごとの `tidb_backups` と、削除済みのインスタンスの分も含む `tidb_organization_backups` で取得し、復元の進み具合は `tidb_restore_status` で確認します。変更フィードには `tidb_changefeeds` と `tidb_changefeed`、選べる容量を返す `tidb_changefeed_ccus` があります。

Starter と従来の Essential については、`serverless_regions`、`serverless_clusters`、`serverless_cluster` に加えて、ブランチの `serverless_branches` と `serverless_branch`、エクスポートの `serverless_exports` と `serverless_export`、インポートの `serverless_imports` と `serverless_import` があります。

Dedicated については、構成を決めるための情報が豊富です。`dedicated_cloud_providers`、`dedicated_regions`、`dedicated_region` でクラウドとリージョンを、`dedicated_node_specs` と `dedicated_node_spec` で選べるノードの仕様を、`dedicated_node_quota` でノード数の上限を調べられます。クラスタは `dedicated_clusters` と `dedicated_cluster`、ログを秘匿する設定は `dedicated_log_redaction_policy` で取得します。プライベート接続には `dedicated_private_link_service`、`dedicated_private_endpoint_connections`、`dedicated_private_endpoint_connection` が、そのほかに `dedicated_imports`、`dedicated_import`、`dedicated_integrations`、`dedicated_changefeeds`、`dedicated_changefeed`、`dedicated_changefeed_rcus` があります。

旧 API については、`v1beta_provider_regions`、`v1beta_clusters`、`v1beta_cluster`、`v1beta_backups`、`v1beta_backup`、`v1beta_restores`、`v1beta_restore`、`v1beta_private_endpoint_service`、`v1beta_private_endpoints`、`v1beta_project_private_endpoints` があります。

Data Service については、`data_apps`、`data_app`、`data_app_data_sources`、`data_app_data_source`、`data_app_endpoints`、`data_app_endpoint`、`data_app_api_keys`、`data_app_api_key`、`data_app_deployments`、`data_app_deployment`、`data_app_system_endpoint_config`、`data_app_chat2query_settings` があります。`data_app_api_spec` は、エンドポイントの OpenAPI 仕様を返します。

組織の管理には、`api_keys`、`api_key`、`members` と、コンソールの操作の記録を返す `audit_logs` を使います。

請求には、月ごとの `billing_bill`、日ごとの明細の `billing_bill_details`、条件を指定して集計する `billing_cost_explorer`、その条件に使える値を返す `billing_cost_explorer_args` があります。取得できる請求は、API の仕様で過去 6 か月までです。

販売パートナー向けの `msp_bill`、`msp_credits`、`msp_discounts`、`msp_customers`、`msp_customer`、`msp_customer_bill` もあります。ただし、元になる API 自体が非推奨で、将来廃止されます。

## アクション

状態の宣言になじまない操作は、[アクション](https://developer.hashicorp.com/terraform/language/invoke-actions)として提供します。利用には Terraform 1.14 以降が必要です。

一時停止と再開には、`dedicated_cluster_pause` と `dedicated_cluster_resume`、`dedicated_changefeed_pause` と `dedicated_changefeed_resume`、`tidb_changefeed_pause` と `tidb_changefeed_resume` を使います。実行中の処理は、`serverless_export_cancel`、`serverless_import_cancel`、`dedicated_import_cancel` で取り消せます。

`serverless_branch_reset` はブランチを親の状態に戻し、ブランチでの変更を破棄します。`data_app_endpoint_test` はエンドポイントを試しに呼び出します。

root パスワードは `dedicated_cluster_reset_root_password` と `tidb_reset_root_password` でも変更できますが、リソースで管理しているデータベースでは、リソースの属性で変更してください。同じように、`member` で管理しているメンバーの権限を `members_batch_update` で変更すると、リソースの設定と食い違います。招待メールの再送には `member_resend_invitation` を使います。

このほかに、MSP の顧客の登録用 URL を発行するエフェメラルリソースの `msp_customer_signup_url` があります。これも非推奨の API によるものです。

## 秘密情報

パスワードや鍵を普通の引数に書くと、state と計画ファイルに平文で保存されます。これを避けるには、名前の末尾に `_wo` が付いた書き込み専用の引数を使います。Terraform 1.11 以降が必要です。Terraform は保存していない値の変化に気付けないので、値を変えるときは `_wo_version` の数字も変えます。

一方、API が発行する秘密情報は保存を避けられません。該当するのは、`api_key` の秘密鍵、`data_app_api_key` の秘密鍵、`dedicated_integration` の Prometheus 用のキーです。これらを使う場合は、state を暗号化し、アクセスできる人を限ってください。

データソースは、Prometheus 用のキーを除き、パスワードや鍵を返しません。

## 宣言できないもの

次のものは、公開されている API 仕様にないため宣言できません。

- SQL ユーザーと、データベース内の権限
- 組み込みのアラートのルールと通知先
- 組織やプロジェクトの予算
- Dedicated と v1beta2 のインスタンスの、自動バックアップの設定
- Dedicated 以外のメトリクスの外部連携
- VPC ピアリングと、プロジェクトの CIDR
- Dedicated の追加のノードグループと、IP アクセスリスト
- Premium の暗号鍵だけを独立して管理すること
  - `tidb` を作成するときの指定はできます。
- 変更フィードが使うプライベート接続先の作成
  - 作成済みの接続先を ID で指定することはできます。

SQL で管理するユーザーや権限には、[mf-troy/tidb](https://registry.terraform.io/providers/mf-troy/tidb/latest) のような SQL 接続のプロバイダを併用できます。

## 動作確認の状況

ここに書いた挙動は、API 仕様と、仕様に基づく擬似サーバーでのテストによるものです。実際の TiDB Cloud では確認していません。
