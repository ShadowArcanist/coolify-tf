package fakeapis

import "strings"

// Catalogs are the lists of the fake clouds, keyed by the Coolify route that answers them
// (GET /api/v1/<cloud>/<list>). Coolify passes the cloud's objects through as they are, after it
// drops Hetzner's deprecated server types and images, DigitalOcean's unavailable regions and sizes
// and private images, and Hostinger's plans that are not KVM: none of these is in the lists, so
// Coolify answers them unchanged. The Coolify emulator answers the same lists, so a test can expect
// the same values from both. The SSH key lists are the keys that each cloud has at the start.
// Do not change them at run time.
var Catalogs = map[string][]map[string]any{
	"/hetzner/locations": {
		{"id": 1, "name": "fsn1", "description": "Falkenstein DC Park 1", "country": "DE", "city": "Falkenstein", "latitude": 50.47612, "longitude": 12.370071, "network_zone": "eu-central"},
		{"id": 2, "name": "nbg1", "description": "Nuremberg DC Park 1", "country": "DE", "city": "Nuremberg", "latitude": 49.452102, "longitude": 11.076665, "network_zone": "eu-central"},
		{"id": 4, "name": "ash", "description": "Ashburn, VA", "country": "US", "city": "Ashburn, VA", "latitude": 39.045821, "longitude": -77.487073, "network_zone": "us-east"},
	},
	"/hetzner/server-types": {
		hetznerServerType(108, "cx23", 2, 4, 40, "x86", "fsn1", "nbg1"),
		hetznerServerType(45, "cax11", 2, 4, 40, "arm", "fsn1", "nbg1"),
		hetznerServerType(22, "cpx11", 2, 2, 40, "x86", "ash"),
	},
	"/hetzner/images": {
		{"id": 161547269, "name": "ubuntu-24.04", "description": "Ubuntu 24.04", "type": "system", "os_flavor": "ubuntu", "os_version": "24.04", "architecture": "x86"},
		{"id": 161547270, "name": "ubuntu-24.04", "description": "Ubuntu 24.04", "type": "system", "os_flavor": "ubuntu", "os_version": "24.04", "architecture": "arm"},
		{"id": 114690387, "name": "debian-12", "description": "Debian 12", "type": "system", "os_flavor": "debian", "os_version": "12", "architecture": "x86"},
	},
	"/hetzner/ssh-keys": {
		{"id": 1001, "name": "ops-laptop", "fingerprint": "b7:2f:30:a0:2f:6c:58:6c:21:04:58:61:ba:06:3b:2f", "public_key": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDdoKzbt5x2gd+lsqmF6NCUf3cNUkU5xB7fjEMbNlbCm ops@laptop"},
	},
	"/hetzner/firewalls": {{"id": 2001, "name": "web"}},
	"/hetzner/networks":  {{"id": 3001, "name": "private", "ip_range": "10.0.0.0/16"}},
	"/digitalocean/regions": {
		{"slug": "fra1", "name": "Frankfurt 1", "available": true, "features": []any{"backups", "ipv6", "metadata"}, "sizes": []any{"s-1vcpu-512mb-10gb", "s-1vcpu-1gb"}},
		{"slug": "nyc3", "name": "New York 3", "available": true, "features": []any{"backups", "ipv6", "metadata"}, "sizes": []any{"s-1vcpu-1gb"}},
	},
	"/digitalocean/sizes": {
		{"slug": "s-1vcpu-512mb-10gb", "description": "Basic", "memory": 512, "vcpus": 1, "disk": 10, "transfer": 0.5, "price_monthly": 4, "price_hourly": 0.00595, "available": true, "regions": []any{"fra1"}},
		{"slug": "s-1vcpu-1gb", "description": "Basic", "memory": 1024, "vcpus": 1, "disk": 25, "transfer": 1, "price_monthly": 6, "price_hourly": 0.00893, "available": true, "regions": []any{"fra1", "nyc3"}},
	},
	"/digitalocean/images": {
		{"id": 159651797, "name": "24.04 (LTS) x64", "distribution": "Ubuntu", "slug": "ubuntu-24-04-x64", "public": true, "type": "base", "description": "Ubuntu 24.04 (LTS) x64", "regions": []any{"fra1", "nyc3"}},
		{"id": 147909327, "name": "12 x64", "distribution": "Debian", "slug": "debian-12-x64", "public": true, "type": "base", "description": "Debian 12 x64", "regions": []any{"fra1", "nyc3"}},
	},
	"/digitalocean/ssh-keys": {
		{"id": 4001, "name": "ops-laptop", "fingerprint": "b7:2f:30:a0:2f:6c:58:6c:21:04:58:61:ba:06:3b:2f", "public_key": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDdoKzbt5x2gd+lsqmF6NCUf3cNUkU5xB7fjEMbNlbCm ops@laptop"},
	},
	"/vultr/regions": {
		{"id": "fra", "city": "Frankfurt", "country": "DE", "continent": "Europe", "options": []any{"ddos_protection"}},
		{"id": "ewr", "city": "New Jersey", "country": "US", "continent": "North America", "options": []any{"ddos_protection", "block_storage_high_perf"}},
	},
	"/vultr/plans": {
		{"id": "vc2-1c-1gb", "vcpu_count": 1, "ram": 1024, "disk": 25, "disk_count": 1, "bandwidth": 1024, "monthly_cost": 5, "type": "vc2", "locations": []any{"fra", "ewr"}},
		{"id": "vc2-1c-2gb", "vcpu_count": 1, "ram": 2048, "disk": 55, "disk_count": 1, "bandwidth": 2048, "monthly_cost": 10, "type": "vc2", "locations": []any{"ewr"}},
	},
	"/vultr/os": {
		{"id": 2284, "name": "Ubuntu 24.04 LTS x64", "arch": "x64", "family": "ubuntu"},
		{"id": 2136, "name": "Debian 12 x64 (bookworm)", "arch": "x64", "family": "debian"},
	},
	"/vultr/ssh-keys": {
		{"id": "cb676a46-66fd-4dfb-b839-443f2e6c0b60", "name": "ops-laptop", "date_created": "2026-01-02T10:00:00+00:00", "ssh_key": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDdoKzbt5x2gd+lsqmF6NCUf3cNUkU5xB7fjEMbNlbCm ops@laptop"},
	},
	"/hostinger/data-centers": {
		{"id": 9, "name": "nl-srv-openstack", "location": "nl", "city": "Amsterdam", "continent": "Europe"},
		{"id": 17, "name": "us-bos-openstack", "location": "us", "city": "Boston", "continent": "North America"},
	},
	"/hostinger/catalog": {
		hostingerItem("kvm1", "KVM 1", 1399, 499),
		hostingerItem("kvm2", "KVM 2", 1599, 699),
	},
	"/hostinger/templates": {
		{"id": 1077, "name": "Ubuntu 24.04 LTS", "description": "Ubuntu 24.04 LTS", "documentation": nil},
		{"id": 1002, "name": "Debian 12", "description": "Debian 12", "documentation": nil},
	},
	"/hostinger/ssh-keys": {
		{"id": 325, "name": "ops-laptop", "key": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDdoKzbt5x2gd+lsqmF6NCUf3cNUkU5xB7fjEMbNlbCm ops@laptop"},
	},
	"/hostinger/post-install-scripts": {
		{"id": 501, "name": "install-tools", "content": "#!/bin/sh\napt-get install -y htop\n", "created_at": "2026-01-02T10:00:00Z", "updated_at": "2026-01-02T10:00:00Z"},
	},
}

func hetznerServerType(id int, name string, cores, memory, disk int, arch string, locations ...string) map[string]any {
	var locs, prices []any
	for _, l := range locations {
		locs = append(locs, map[string]any{"id": len(locs) + 1, "name": l, "deprecation": nil, "available": true})
		prices = append(prices, map[string]any{
			"location":      l,
			"price_hourly":  map[string]any{"net": "0.0060000000", "gross": "0.0071400000"},
			"price_monthly": map[string]any{"net": "3.4900000000", "gross": "4.1531000000"},
		})
	}
	return map[string]any{
		"id": id, "name": name, "description": strings.ToUpper(name), "cores": cores, "memory": memory, "disk": disk,
		"architecture": arch, "cpu_type": "shared", "storage_type": "local", "deprecated": false, "prices": prices, "locations": locs,
	}
}

func hostingerItem(plan, name string, price, firstPrice int) map[string]any {
	id := "hostingercom-vps-" + plan
	return map[string]any{
		"id": id, "name": name, "category": "VPS",
		"prices": []any{
			map[string]any{"id": id + "-usd-1m", "name": name + " (billed every month)", "currency": "USD", "price": price, "first_period_price": firstPrice, "period": 1, "period_unit": "month"},
			map[string]any{"id": id + "-usd-12m", "name": name + " (billed every year)", "currency": "USD", "price": price * 12, "first_period_price": firstPrice * 12, "period": 12, "period_unit": "month"},
		},
	}
}
