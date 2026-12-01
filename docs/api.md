# API

## `GET /health/<name>`

| Response | Status | Meaning |
|---|---|---|
| `ok\n` | `200` | Target responded 2xx or 3xx |
| `unreachable\n` | `503` | Connection failed or 4xx/5xx |
| `unknown target: <name>\n` | `404` | Target not in config |

Zond does NOT follow redirects — the 3xx response itself is the contract.
A `302` from `/` to `/login` is healthy; `404` is not.

## `GET /` or `GET /health`

Returns one line per target, overall `200` if all healthy:

```
OK metube
KO grafana
OK ollama
```

The plain-text answers expose no internal URLs or other details. Overall status is `503` if any
target is down.

## JSON with latency

Send exactly `Accept: application/json`, with no other types or parameters, to
any endpoint above to get the same status codes with a JSON body that adds each
probe's duration in whole milliseconds. Any other `Accept` header, or none, keeps
the plain text above.

```console
$ curl -H 'Accept: application/json' localhost:8080/health/metube
{"name":"metube","ok":true,"latency_ms":12}

$ curl -H 'Accept: application/json' localhost:8080/health
{"ok":false,"targets":[{"name":"metube","ok":true,"latency_ms":12},{"name":"grafana","ok":false,"latency_ms":5000}]}
```

A failed probe reports how long it took to fail: a timeout shows the target's
timeout. An unknown name still answers `404` in plain text.
