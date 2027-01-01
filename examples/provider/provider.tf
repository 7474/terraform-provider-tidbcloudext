terraform {
  required_providers {
    tidbcloudext = {
      source = "7474/tidbcloudext"
    }
  }
}

# The API key can also be set with the environment variables
# TIDBCLOUD_PUBLIC_KEY and TIDBCLOUD_PRIVATE_KEY.
provider "tidbcloudext" {
  public_key  = var.tidbcloud_public_key
  private_key = var.tidbcloud_private_key
}

variable "tidbcloud_public_key" {
  type = string
}

variable "tidbcloud_private_key" {
  type      = string
  sensitive = true
}
