# Stop a server at a set time, once. Another time or server replaces the action.
resource "apidly_scheduled_action" "stop_tonight" {
  action    = "stop"
  server_id = apidly_server.notebook.id
  run_at    = "2026-12-24T22:00:00Z"
  time_zone = "Europe/Berlin"
}
