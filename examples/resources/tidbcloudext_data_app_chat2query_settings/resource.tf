resource "tidbcloudext_data_app" "chat2query" {
  project_id   = "1234567890"
  display_name = "chat2query"
  app_type     = "CHAT2QUERY"
}

resource "tidbcloudext_data_app_chat2query_settings" "example" {
  data_app_id   = tidbcloudext_data_app.chat2query.data_app_id
  language_code = "English"
  llm_model     = "gpt-4o-mini"
}
