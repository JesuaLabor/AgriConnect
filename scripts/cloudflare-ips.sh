#!/usr/bin/env bash
# Prints Cloudflare's published address ranges as one comma-separated line, for TRUSTED_PROXIES when the API is behind Cloudflare.
# (Cloudflare changes the list rarely; re-run this and compare when you review SECURITY_SETUP.md.)
set -euo pipefail
{ curl -fsS https://www.cloudflare.com/ips-v4; echo; curl -fsS https://www.cloudflare.com/ips-v6; } | grep -E '^[0-9a-fA-F:.]+/[0-9]+$' | paste -sd, -
