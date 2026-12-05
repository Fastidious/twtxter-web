#!/bin/sh
# Smoke test of the deployment: Caddy in front of a real pod gets
# certificates (from its own local CA, so it works offline) only for the
# pod's domain and for verified custom domains, as the pod's ask endpoint
# says; and a verified domain serves its owner's feed and nothing else.
#
#   make build && CADDY=/path/to/caddy deploy/smoke.sh
#
# Everything lives in a temporary folder: Caddy's certificates included,
# and nothing goes into the system's trust store.
set -eu

BIN=${BIN:-./bin/twtxter-web}
CADDY=${CADDY:-caddy}
POD=127.0.0.1:18080
HTTPS=18443
dir=$(mktemp -d)
pids=""
cleanup() {
	for p in $pids; do kill "$p" 2>/dev/null || true; done
	wait 2>/dev/null || true
	rm -rf "$dir"
}
trap cleanup EXIT INT TERM

fails=0
check() { # name, then a command that succeeds when the check passes
	name=$1
	shift
	if "$@"; then echo "ok    $name"; else echo "FAIL  $name"; fails=$((fails + 1)); fi
}
# https on a name, through Caddy on loopback, trusting its local CA.
on() { # host path [curl args...]
	host=$1 path=$2
	shift 2
	curl -sS --max-time 10 --resolve "$host:$HTTPS:127.0.0.1" --cacert "$dir/root.crt" "$@" "https://$host:$HTTPS$path"
}

"$BIN" serve -data "$dir/data" -listen "$POD" -public-url "https://pod.test" 2>"$dir/pod.log" &
pids="$pids $!"
for _ in $(seq 50); do curl -sf -o /dev/null "http://$POD/api/session" && break; sleep 0.2; done

cat >"$dir/Caddyfile" <<EOF
{
	admin off
	skip_install_trust
	storage file_system $dir/caddy
	http_port 18081
	https_port $HTTPS
	on_demand_tls {
		ask http://$POD/_caddy/ask
	}
}
https:// {
	tls internal {
		on_demand
	}
	reverse_proxy $POD
}
EOF
# A home of its own, or Caddy autosaves into the user's.
mkdir -p "$dir/home"
HOME="$dir/home" XDG_CONFIG_HOME="$dir/home/config" XDG_DATA_HOME="$dir/home/data" \
	"$CADDY" run --config "$dir/Caddyfile" --adapter caddyfile 2>"$dir/caddy.log" &
pids="$pids $!"
for _ in $(seq 50); do [ -f "$dir/caddy/pki/authorities/local/root.crt" ] && break; sleep 0.2; done
cp "$dir/caddy/pki/authorities/local/root.crt" "$dir/root.crt"

# The admin, through Caddy: the pod's cookies are https-only.
token=$(sed -n 's/.*setup#token=\([A-Za-z0-9_-]*\).*/\1/p' "$dir/pod.log" | head -1)
check "the pod's own domain gets a certificate" \
	sh -c "curl -sS --max-time 10 --resolve pod.test:$HTTPS:127.0.0.1 --cacert $dir/root.crt -o /dev/null https://pod.test:$HTTPS/api/session"
on pod.test /api/setup -c "$dir/jar" -o /dev/null -H 'Content-Type: application/json' \
	-d "{\"token\":\"$token\",\"nick\":\"ada\",\"password\":\"ada's password\"}"
for host in feed.test waiting.test; do
	on pod.test /api/me/domains -b "$dir/jar" -o /dev/null -H 'Content-Type: application/json' -d "{\"host\":\"$host\"}"
done
"$BIN" admin verify -data "$dir/data" feed.test 2>/dev/null

check "a verified domain gets a certificate and serves the feed" \
	sh -c "curl -sS --max-time 10 --resolve feed.test:$HTTPS:127.0.0.1 --cacert $dir/root.crt https://feed.test:$HTTPS/twtxt.txt | grep -q '^# nick = ada'"
check "and nothing but the feed: the app stays on the pod" \
	sh -c "[ \"\$(curl -s -o /dev/null -w '%{http_code} %{redirect_url}' --max-time 10 --resolve feed.test:$HTTPS:127.0.0.1 --cacert $dir/root.crt https://feed.test:$HTTPS/settings)\" = '301 https://pod.test/~ada' ]"
check "a domain still waiting for its DNS record gets none" \
	sh -c "! curl -s -o /dev/null --max-time 10 --resolve waiting.test:$HTTPS:127.0.0.1 --cacert $dir/root.crt https://waiting.test:$HTTPS/twtxt.txt"
check "nor does a domain nobody added" \
	sh -c "! curl -s -o /dev/null --max-time 10 --resolve stranger.test:$HTTPS:127.0.0.1 --cacert $dir/root.crt https://stranger.test:$HTTPS/"
check "the pod tells Caddy yes for the verified domain, no for the others" \
	sh -c "[ \"\$(curl -s -o /dev/null -w '%{http_code}' 'http://$POD/_caddy/ask?domain=feed.test') \$(curl -s -o /dev/null -w '%{http_code}' 'http://$POD/_caddy/ask?domain=waiting.test')\" = '200 404' ]"

if [ "$fails" -gt 0 ]; then
	echo "$fails failed. Caddy's log:"
	tail -20 "$dir/caddy.log"
	exit 1
fi
echo "all passed"
