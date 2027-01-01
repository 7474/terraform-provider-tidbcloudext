# 導入手順

このプロバイダは Terraform Registry に登録していません。配布物を手元の決まった場所に置くと、Terraform はレジストリに問い合わせず、そこから読み込みます（[暗黙のローカルミラー](https://developer.hashicorp.com/terraform/cli/config/config-file#implied-local-mirror-directories)）。

## プロバイダを置く

### リリースの配布物を使う

[Releases](https://github.com/7474/terraform-provider-tidbcloudext/releases) の zip を、展開せずに置きます。`VERSION` と `PLATFORM` は環境に合わせて変えてください。

```bash
VERSION=0.0.1
PLATFORM=darwin_arm64
MIRROR="$HOME/.terraform.d/plugins/registry.terraform.io/7474/tidbcloudext"
ZIP="terraform-provider-tidbcloudext_${VERSION}_${PLATFORM}.zip"
mkdir -p "$MIRROR" &&
  curl -fL -o "$MIRROR/$ZIP" "https://github.com/7474/terraform-provider-tidbcloudext/releases/download/v${VERSION}/${ZIP}"
```

`PLATFORM` の例

- macOS: `darwin_arm64`、`darwin_amd64`
- Linux: `linux_amd64`、`linux_arm64`

Windows では、`%APPDATA%\terraform.d\plugins` の下に同じ構成で置きます。

### ソースからビルドする

リリースがまだない場合や、`main` の最新を使う場合はこちらです。Go が必要です。

```bash
git clone https://github.com/7474/terraform-provider-tidbcloudext.git
```

```bash
make -C terraform-provider-tidbcloudext install-local VERSION=0.0.1
```

`VERSION` は手元だけの番号です。ただし `0.0.0` は Terraform が受け付けません。

## API キーを用意する

[TiDB Cloud のコンソール](https://tidbcloud.com/org-settings/api-keys)で API キーを発行し、環境変数に設定します。発行できるのは組織のオーナーだけです。

```bash
export TIDBCLOUD_PUBLIC_KEY=...
```

```bash
export TIDBCLOUD_PRIVATE_KEY=...
```

最初の動作確認には、読み取りだけができる権限のキーを使うと安全です。

## 構成を書く

レジストリから使う場合と同じ書き方です。後でレジストリに登録しても、構成を変える必要はありません。

```terraform
terraform {
  required_providers {
    tidbcloudext = {
      source  = "7474/tidbcloudext"
      version = "0.0.1"
    }
  }
}

provider "tidbcloudext" {}

data "tidbcloudext_projects" "all" {}

output "projects" {
  value = data.tidbcloudext_projects.all.projects[*].name
}
```

```bash
terraform init
```

```bash
terraform plan
```

プロジェクトの名前が表示されれば、導入は完了です。この構成は読み取りだけなので、TiDB Cloud には何も作られません。`init` で `(unauthenticated)` と表示されるのは、署名を検証していないという意味で、この方法では正常です。

## チームと CI で使う

プロバイダは、Terraform を実行する全ての環境に置く必要があります。CI では、`terraform init` の前に配布物を置く手順を加えてください。

`.terraform.lock.hcl` には、プロバイダのハッシュが OS ごとに記録されます。macOS の手元と Linux の CI のように環境が混ざる場合は、両方の zip を置いたうえで次のコマンドを実行し、結果をコミットします。しないと、もう一方の環境の `init` が失敗します。

```bash
terraform providers lock -fs-mirror="$HOME/.terraform.d/plugins" -platform=darwin_arm64 -platform=linux_amd64 registry.terraform.io/7474/tidbcloudext
```

ソースからビルドしたものは、ビルドのたびにハッシュが変わることがあります。チームで使うなら、リリースの配布物を使ってください。

## 更新する

新しいバージョンを同じ場所に置き、構成の `version` を変えて、次のコマンドを実行します。

```bash
terraform init -upgrade
```

同じ番号のまま中身を入れ替えると、ハッシュが合わずに `init` が失敗します。番号を変えるか、ロックファイルの該当部分を消してください。
