# 開発ガイド

## 設計

[プロバイダの設計原則](https://developer.hashicorp.com/terraform/plugin/best-practices/hashicorp-provider-design-principles)に従い、[Terraform Plugin Framework](https://developer.hashicorp.com/terraform/plugin/framework) で実装しています。

- 単一の API を対象にする
  - TiDB Cloud API だけを扱います。SQL で管理するものは対象外です。
- リソースは API の 1 オブジェクトを表す
  - 複数のオブジェクトの組み合わせはモジュールの役割です。
- スキーマを API に合わせる
  - OpenAPI 仕様からスキーマを導出し、差異は定義に理由とともに書きます。
- リソースをインポート可能にする
  - 全リソースが ID と `identity` によるインポートに対応します。
- 後方互換性を保つ
  - [セマンティックバージョニング](https://developer.hashicorp.com/terraform/plugin/best-practices/versioning)に従います。

### 構成

- `internal/apispec`
  - `specs/` は公開されている OpenAPI 仕様を正規化したものです。手で編集しません。
  - 仕様をフィールドの一覧に変換します。
- `internal/client`
  - Digest 認証、リトライ、エラーの解釈を行う HTTP クライアントです。
- `internal/mirror`
  - GitHub Releases から、ネットワークミラーの索引を作ります。
- `internal/provider`
  - `resources_*.go`、`data_sources.go`、`actions.go` は、API のオペレーションによる定義です。
  - `attribute.go` と `schema.go` は、フィールドから Terraform のスキーマを作ります。
  - `value.go` は、計画、リクエスト、レスポンス、state の間で値を変換します。
  - `resource.go`、`data_source.go`、`action.go` は、全ての定義に共通の実装です。

### 値の扱い

- 適用後の state
  - 計画で決まっている値はそのまま保存し、未知の値だけをレスポンスから取得します。
- 更新時の state
  - レスポンスの値を採用します。
  - API が省略した入力は以前の値を保ちます。`false` や空文字列が省略されることがあるためです。
  - 省略に意味がある属性には `clearWhenAbsent` を指定します。
- シークレット
  - 判定はフィールド名で行います（`attribute.go` の `secretInputs` と `secretOutputs`）。
  - リソースの入力には、書き込み専用の引数を自動で追加します。API はマスクした値を返すため、レスポンスの値は使いません。
  - データソースからは除外します。有効な値が返る保証がなく、返された場合は state に残るためです。
  - 概要と属性の警告は `secrets.go` が自動で生成します。警告の漏れは `TestSecrets` が検出します。

## 開発の流れ

必要なもの

- [Go](https://go.dev/doc/install)（バージョンは `go.mod` を参照）
- [Terraform](https://developer.hashicorp.com/terraform/install) 1.14 以降
- [golangci-lint](https://golangci-lint.run/docs/welcome/install/)

```bash
make test
```

```bash
make lint
```

```bash
make generate
```

テストは、API 仕様に照らしてリクエストを検証する擬似サーバーに対して実際の Terraform を実行します。TiDB Cloud の認証情報は不要です。

手元のビルドを使うには、[`dev_overrides`](https://developer.hashicorp.com/terraform/cli/config/config-file#development-overrides-for-provider-developers) を設定します。

## API の更新への追従

```bash
make update-api
```

- `internal/apispec/specs` の差分で API の変更を確認します。
- `make test` を実行します。
  - 新しいオペレーションがあると `TestOperationCoverage` が失敗するので、定義を追加します。
- リソースには `resource_cases_test.go` のテストと `examples/` の例を追加します。
- `RESOURCES.md` に説明を追加します。
  - 記載の漏れは `TestGuide` が検出します。
- `make generate` を実行し、`docs/` の差分で利用者への影響を確認します。

## リリース

`v` で始まるタグを push すると、GitHub Actions が配布物をビルドし、GitHub Releases に公開します。続けて、利用者が `terraform init` で取得するための索引を公開します。

- `CHANGELOG.md` を更新してからタグを付けます。
- 最初の番号は `v0.0.1` 以降にします。
  - Terraform は `0.0.0` を有効なバージョンとして扱いません。

索引は GitHub Pages で公開します。

- 最初のリリースの前に、リポジトリの設定で Pages を有効にします。
  - 「Source」に「GitHub Actions」を選びます。
- リリースの処理が、`main` で `Mirror` ワークフローを起動します。
  - `github-pages` 環境の既定の保護が、タグからのデプロイを許可しないためです。
- 利用者向けの案内ページも、索引と一緒に公開します。
  - `internal/mirror/page.html` を変更して `main` にマージすると、自動で反映されます。
  - 設定例は `INSTALL.md` と同じ内容にします。食い違いはテストが検出します。
- リリースを変更または削除したときは、`Mirror` ワークフローを手動で実行して索引を作り直します。

配布物の署名は省略できます。

- リポジトリのシークレットに `GPG_PRIVATE_KEY` がなければ、署名せずに公開します。
- [Terraform Registry に登録する](https://developer.hashicorp.com/terraform/registry/providers/publishing)ときは署名が必要です。
  - `GPG_PRIVATE_KEY` と `PASSPHRASE` を設定します。
  - 対になる公開鍵を Registry に登録します。
