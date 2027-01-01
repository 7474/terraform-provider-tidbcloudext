data "tidbcloudext_billing_cost_explorer" "example" {
  filter = {
    time_range = {
      start_date = "2026-01-01"
      end_date   = "2026-01-31"
    }
  }
  groups = {
    group_by         = ["service"]
    time_granularity = "month"
  }
}
