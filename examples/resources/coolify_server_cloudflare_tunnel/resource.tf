# Coolify reaches the server through a Cloudflare Tunnel: the server's ip is the SSH host name
# of the tunnel. Set up the tunnel (cloudflared) yourself.
resource "coolify_server" "tunnel" {
  name             = "tunnel"
  ip               = "ssh.example.com"
  private_key_uuid = coolify_private_key.example.uuid
}

resource "coolify_server_cloudflare_tunnel" "example" {
  server_uuid          = coolify_server.tunnel.uuid
  is_cloudflare_tunnel = true
}
