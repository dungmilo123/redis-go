# redis-go

A Redis-compatible server written in Go that speaks the RESP protocol.

## Supported commands

- `PING`
- `ECHO`
- `SET key value [EX seconds | PX milliseconds] [NX | XX]`
- `GET key` (honors key expiry)

## Build and run

```sh
make build
./bin/redis-go
```

The server listens on `0.0.0.0:6379`.

## Tests

```sh
make test   # unit and integration tests
make race   # tests with the race detector
make vet    # go vet
make ci     # gofmt check, vet, build, race tests
```
