# Import an existing record by "<service_uuid>/<hostname>", or
# "<service_uuid>/<hostname>/<address>" when the hostname has an A and an AAAA record.
terraform import coolify_service_dns.tools og888os/tools.example.com
