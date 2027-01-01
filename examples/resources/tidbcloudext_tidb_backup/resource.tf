resource "tidbcloudext_tidb_backup" "example" {
  tidb_id             = tidbcloudext_tidb.example.tidb_id
  name                = "before-migration"
  wait_for_completion = true
}
