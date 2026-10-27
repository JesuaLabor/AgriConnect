#!/usr/bin/env bash
# Security smoke test against a running API (e.g. a local build or staging).
# Usage: BASE=http://localhost:8080 ./smoke.sh     (never point at production data you care about)
BASE=${BASE:-http://localhost:8080}
fail=0
code() { curl -s -o /dev/null -w '%{http_code}' "$@"; }
check() { # name want got
  if [ "$2" = "$3" ]; then echo "ok   $1"; else echo "FAIL $1 (want $2, got $3)"; fail=1; fi
}
J='Content-Type: application/json'
RUN=$RANDOM

check "health"                    200 "$(code $BASE/api/health)"
check "register super_admin"      400 "$(code -X POST -H "$J" $BASE/api/auth/register -d "{\"email\":\"sa$RUN@x.com\",\"password\":\"password1\",\"role\":\"super_admin\",\"firstName\":\"A\",\"lastName\":\"B\"}")"
check "register bad email"        400 "$(code -X POST -H "$J" $BASE/api/auth/register -d '{"email":"nope","password":"password1","role":"buyer","firstName":"A","lastName":"B"}')"
check "default admin creds"       401 "$(code -X POST -H "$J" $BASE/api/auth/login -d '{"email":"superadmin@agriconnect.gov.ph","password":"SuperAdmin123!"}')"
check "admin route, no token"     401 "$(code $BASE/api/admin/users)"
check "admin route, garbage token" 401 "$(code -H 'Authorization: Bearer abc' $BASE/api/admin/users)"
check "audit logs, no token"       401 "$(code $BASE/api/audit-logs)"
check "audit logs write route"    401 "$(code -X POST $BASE/api/audit-logs)"
check "program list, no token"    401 "$(code $BASE/api/programs/507f1f77bcf86cd799439011/list)"
check "program list upload, no token" 401 "$(code -X PUT $BASE/api/programs/507f1f77bcf86cd799439011/list)"
check "upload, no token"          401 "$(code -X POST $BASE/api/upload)"
check "foreign CORS origin"       0   "$(curl -si -H 'Origin: https://evil.example' $BASE/api/health | grep -ic '^access-control-allow-origin')"
check "nosniff header"            1   "$(curl -sI $BASE/api/health | grep -ic '^x-content-type-options: nosniff')"
exit $fail
