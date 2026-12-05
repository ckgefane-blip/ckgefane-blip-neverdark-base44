#!/bin/sh
set -eu
root=$1
tmp=$(mktemp -d /tmp/neverdark-nexus.XXXXXXXX)
ns1="nxc-$$"
ns2="nxg-$$"
veth1="nc$$"
veth2="ng$$"
gpid=''
cpid=''
cleanup(){
 [ -z "$cpid" ] || kill "$cpid" 2>/dev/null || true
 [ -z "$gpid" ] || kill "$gpid" 2>/dev/null || true
 [ -z "$cpid" ] || wait "$cpid" 2>/dev/null || true
 [ -z "$gpid" ] || wait "$gpid" 2>/dev/null || true
 ip netns del "$ns1" 2>/dev/null || true
 ip netns del "$ns2" 2>/dev/null || true
 case "$tmp" in /tmp/neverdark-nexus.*) find "$tmp" -maxdepth 1 -type f -delete; rmdir -- "$tmp" ;; esac
}
trap cleanup EXIT
openssl req -x509 -newkey ed25519 -nodes -days 1 -subj /CN=nexus-lab -keyout "$tmp/ca.key" -out "$tmp/ca.pem" >/dev/null 2>&1
for role in server client; do
 openssl req -new -newkey ed25519 -nodes -subj "/CN=nexus-$role" -keyout "$tmp/$role.key" -out "$tmp/$role.csr" >/dev/null 2>&1
 if [ "$role" = server ]; then
  printf 'extendedKeyUsage=serverAuth\nsubjectAltName=IP:192.0.2.1\n' > "$tmp/$role.ext"
 else
  printf 'extendedKeyUsage=clientAuth\n' > "$tmp/$role.ext"
 fi
 openssl x509 -req -days 1 -in "$tmp/$role.csr" -CA "$tmp/ca.pem" -CAkey "$tmp/ca.key" -CAcreateserial -extfile "$tmp/$role.ext" -out "$tmp/$role.pem" >/dev/null 2>&1
done
fingerprint=$(openssl x509 -in "$tmp/client.pem" -outform DER | sha256sum | cut -d ' ' -f 1)
ip netns add "$ns1"
ip netns add "$ns2"
ip link add "$veth1" type veth peer name "$veth2"
ip link set "$veth1" netns "$ns1"
ip link set "$veth2" netns "$ns2"
ip -n "$ns1" link set lo up
ip -n "$ns2" link set lo up
ip -n "$ns1" addr add 192.0.2.2/24 dev "$veth1"
ip -n "$ns2" addr add 192.0.2.1/24 dev "$veth2"
ip -n "$ns1" link set "$veth1" up
ip -n "$ns2" link set "$veth2" up
ip netns exec "$ns2" "$root/nexus-lab-gateway-linux" -listen 192.0.2.1:4433 -tun nxgateway -cert "$tmp/server.pem" -key "$tmp/server.key" -device-ca "$tmp/ca.pem" -device-sha256 "$fingerprint" -device-addresses 198.51.100.2/32,2001:db8::2/128 &
gpid=$!
ip netns exec "$ns1" "$root/nexus-lab-client-linux" -gateway 192.0.2.1:4433 -tun nxclient -cert "$tmp/client.pem" -key "$tmp/client.key" -gateway-ca "$tmp/ca.pem" -addresses 198.51.100.2/32,2001:db8::2/128 &
cpid=$!
for i in $(seq 1 50); do
 if ip -n "$ns1" link show nxclient >/dev/null 2>&1 && ip -n "$ns2" link show nxgateway >/dev/null 2>&1; then break; fi
 sleep 0.1
done
ip -n "$ns1" link set nxclient up
ip -n "$ns2" link set nxgateway up
ip -n "$ns1" addr add 198.51.100.2 peer 198.51.100.1 dev nxclient
ip -n "$ns2" addr add 198.51.100.1 peer 198.51.100.2 dev nxgateway
ip -n "$ns1" -6 addr add 2001:db8::2 peer 2001:db8::1 dev nxclient nodad
ip -n "$ns2" -6 addr add 2001:db8::1 peer 2001:db8::2 dev nxgateway nodad
ip netns exec "$ns1" ping -c 3 -W 2 198.51.100.1
ip netns exec "$ns1" ping -6 -c 3 -W 2 2001:db8::1

ip netns exec "$ns1" ping -6 -s 1232 -c 3 -W 2 2001:db8::1
