# 導入手順

このプロバイダは Terraform Registry に登録していません。代わりに、GitHub Pages に置いた索引を[ネットワークミラー](https://developer.hashicorp.com/terraform/internals/provider-network-mirror-protocol)として使います。一度設定すれば、`terraform init` が GitHub Releases から配布物を取得します。

## ミラーを設定する

Terraform の[設定ファイル](https://developer.hashicorp.com/terraform/cli/config/config-file)に次の内容を書きます。macOS と Linux では `~/.terraformrc`、Windows では `%APPDATA%\terraform.rc` です。

```terraform
provider_installation {
  network_mirror {
    url     = "https://7474.github.io/terraform-provider-tidbcloudext/"
    include = ["registry.terraform.io/7474/tidbcloudext"]
  }
  direct {
    exclude = ["registry.terraform.io/7474/tidbcloudext"]
  }
}
```

他のプロバイダは、これまでどおりレジストリから取得されます。すでに `provider_installation` がある場合は、`network_mirror` のブロックを加え、既存の `direct` に `exclude` を加えてください。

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

レジストリから使う場合と同じ書き方です。後でレジストリに登録しても、ミラーの設定を消すだけで、構成を変える必要はありません。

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

プロジェクトの名前が表示されれば、導入は完了です。この構成は読み取りだけなので、TiDB Cloud には何も作られません。`init` で表示される `(verified checksum)` は、リリースのチェックサムと一致したことを示します。

`init` で「Incomplete lock file information」という警告が出ることがあります。取得は成功しています。複数の OS で使う場合は、次の節の手順でロックファイルを補ってください。

## チームと CI で使う

ミラーの設定は、Terraform を実行する全ての環境に必要です。CI では、設定ファイルをリポジトリに置き、環境変数で指定すると簡単です。

```bash
export TF_CLI_CONFIG_FILE="$PWD/terraform.rc"
```

`.terraform.lock.hcl` には、プロバイダのハッシュが OS ごとに記録されます。macOS の手元と Linux の CI のように環境が混ざる場合は、次のコマンドを実行し、結果をコミットします。しないと、もう一方の環境の `init` が失敗することがあります。

```bash
terraform providers lock -net-mirror=https://7474.github.io/terraform-provider-tidbcloudext/ -platform=darwin_arm64 -platform=linux_amd64 registry.terraform.io/7474/tidbcloudext
```

## 更新する

構成の `version` を変えて、次のコマンドを実行します。

```bash
terraform init -upgrade
```

## ミラーを使わない方法

ミラーに接続できない環境や、リリース前の `main` を試す場合は、プロバイダを手元に置きます。Terraform は、決まった場所にあるプロバイダを[自動で見つけます](https://developer.hashicorp.com/terraform/cli/config/config-file#implied-local-mirror-directories)。ミラーの設定ファイルを作っている場合は、この方法が働かないので、先に外してください。

### 配布物を置く

[Releases](https://github.com/7474/terraform-provider-tidbcloudext/releases) の zip を、展開せずに置きます。`VERSION` と `PLATFORM` は環境に合わせて変えてください。

```bash
VERSION=0.0.1
PLATFORM=darwin_arm64
MIRROR="$HOME/.terraform.d/plugins/registry.terraform.io/7474/tidbcloudext"
ZIP="terraform-provider-tidbcloudext_${VERSION}_${PLATFORM}.zip"
mkdir -p "$MIRROR" &&
  curl -fL -o "$MIRROR/$ZIP" "https://github.com/7474/terraform-provider-tidbcloudext/releases/download/v${VERSION}/${ZIP}"
```

Windows では、`%APPDATA%\terraform.d\plugins` の下に同じ構成で置きます。

### ソースからビルドする

Go が必要です。

```bash
git clone https://github.com/7474/terraform-provider-tidbcloudext.git
```

```bash
make -C terraform-provider-tidbcloudext install-local VERSION=0.0.1
```

`VERSION` は手元だけの番号です。ただし `0.0.0` は Terraform が受け付けません。同じ番号のまま中身を入れ替えると、ハッシュが合わずに `init` が失敗します。番号を変えるか、ロックファイルの該当部分を消してください。
