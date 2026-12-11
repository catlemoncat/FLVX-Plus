#!/usr/bin/env bash
# Extract the actual pure config-builder functions; use real model record types.
# This is not a full panel or agent build: external dependencies are intentionally excluded.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/internal/plus/weighted" "$tmp/handler" "$tmp/native" "$tmp/internal/relaysecurity" "$tmp/internal/plus/natendpoint"
cp "$root/go-backend/internal/relaysecurity/auth.go" "$tmp/internal/relaysecurity/"
cp "$root/go-backend/internal/plus/weighted/weighted.go" "$tmp/internal/plus/weighted/"
cp "$root/go-backend/internal/http/handler/plus_weighted_test.go" "$root/go-backend/internal/http/handler/plus_nat_test.go" "$root/go-backend/internal/http/handler/plus_nat.go" "$tmp/handler/"
cp "$root/go-backend/internal/plus/natendpoint/"*.go "$tmp/internal/plus/natendpoint/"
# Original GOST random weighted selection helper, unmodified.
cp "$root/go-gost/x/selector/weighted.go" "$tmp/native/"
python3 - "$root" "$tmp" <<'PY'
import pathlib,re,sys
root,tmp=map(pathlib.Path,sys.argv[1:])
source=(root/'go-backend/internal/http/handler/control_plane.go').read_text()
model=(root/'go-backend/internal/store/model/model.go').read_text()
parts=['package handler\nimport("fmt";"net";"net/url";"strconv";"strings";"database/sql";"errors";"go-backend/internal/plus/weighted";"go-backend/internal/relaysecurity";"go-backend/internal/plus/natendpoint";"encoding/json")\n']
for kind in ('ForwardRecord','TunnelRecord','NodeRecord','ChainNodeRecord'):
    m=re.search(r'^type '+kind+r' struct \{\n.*?^\}',model,re.M|re.S); assert m,kind
    parts.append(m.group()); parts.append('type '+kind[0].lower()+kind[1:]+' = '+kind)
m=re.search(r'^type forwardRuntimeLimiters struct \{\n.*?^\}',source,re.M|re.S); assert m; parts.append(m.group())
for name in ('splitRemoteTargets','buildForwardServiceConfigs','buildForwarderNodes','ensureServiceMetadata','normalizeForwardProxyProtocol','processServerAddress','normalizeServerAddressInput','looksLikeIPv6'):
    m=re.search(r'^func '+name+r'\(.*?^\}',source,re.M|re.S); assert m,name; parts.append(m.group())
mut=(root/'go-backend/internal/http/handler/mutations.go').read_text()
for kind in ('tunnelRuntimeNode','tunnelCreateState'):
    m=re.search(r'^type '+kind+r' struct \{\n.*?^\}',mut,re.M|re.S); assert m,kind; parts.append(m.group())
for name in ('buildTunnelChainConfig','selectTunnelDialHost','nodeDisplayName','isTCPTunnelProtocol','isKCPTunnelProtocol','buildTunnelDialerConfig','nodeSupportsV4','nodeSupportsV6','pickNodeAddressV4','pickNodeAddressV6','defaultString','validateWeightedTunnelGroups','buildTunnelChainServiceConfig','buildTunnelListenerConfig','tunnelEndpointAddress','natFromItem','asString','asInt','asInt64','asAnySlice','asMapSlice','asMap','validateLocalNodePort','parsePortRangeMinMax'):
    m=re.search(r'^func '+name+r'\(.*?^\}',mut,re.M|re.S); assert m,name; parts.append(m.group())
best=(root/'go-backend/internal/http/handler/tunnel_best_exit.go').read_text()
for name in ('isBestTunnelStrategy','runtimeTunnelStrategy'):
    m=re.search(r'^func '+name+r'\(.*?^\}',best,re.M|re.S); assert m,name; parts.append(m.group())
parts.append('const tunnelStrategyBest="best"; const bestExitRuntimeStrategy="fifo"')
# This exact predicate's constant comes from runtime/nftables/types.go.
nft=(root/'go-backend/internal/http/handler/nftables_runtime.go').read_text()
m=re.search(r'^func isNftablesForwardMode\(.*?^\}',nft,re.M|re.S); assert m
parts.append(m.group().replace('runtimenft.ModeNftables','"nftables"'))
(tmp/'handler/config.go').write_text('\n\n'.join(parts)+'\n')
PY
cat > "$tmp/go.mod" <<'MOD'
module go-backend

go 1.23.2
MOD
cp "$root/plus-tests/weighted-socket-isolated.go.txt" "$tmp/handler/socket_test.go"
(cd "$tmp" && GOTOOLCHAIN=local GOPROXY=off go test -race -v ./...)
