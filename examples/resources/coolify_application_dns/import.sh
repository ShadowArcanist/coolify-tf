# Import an existing record by "<application_uuid>/<hostname>", or
# "<application_uuid>/<hostname>/<address>" when the hostname has an A and an AAAA record.
terraform import coolify_application_dns.app og888os/app.example.com
