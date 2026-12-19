# redis-go

A Redis-compatible server written in Go that speaks the RESP protocol.

## Supported commands

### Connection and core

- `PING [message]` — replies `PONG`, or returns `message` as a bulk string when given.
- `ECHO message` — returns `message` as a bulk string.

### Strings

- `SET key value [EX seconds | PX milliseconds] [NX | XX]` — `EX`/`PX` set a TTL in seconds/milliseconds, `NX` writes only when the key is absent, and `XX` writes only when it exists. `NX` and `XX` are mutually exclusive, and at most one expiry option is accepted. Returns `OK`, or a nil bulk string when `NX`/`XX` prevented the write.
- `GET key` — returns the value, or a nil bulk string when the key is absent; expired keys read as absent.
- `INCR key` — atomically increments the integer stored at `key` and returns the new value, starting from `0` when the key is absent.

### Lists

- `RPUSH key element [element ...]` — appends elements, returns the resulting list length.
- `LPUSH key element [element ...]` — prepends elements, returns the resulting list length.
- `LPOP key [count]` — without `count`, removes and returns the head as a bulk string (nil when the list is empty); with `count`, returns an array of up to `count` elements.
- `LRANGE key start stop` — returns the inclusive range; negative indexes count from the end and out-of-range bounds are clamped.
- `LLEN key` — returns the list length.
- `BLPOP key [key ...] timeout` — pops the head of the first non-empty list and returns `[key, element]`; `timeout` is a float in seconds, with `0` blocking forever. Inside `MULTI` it never blocks: `EXEC` returns a nil array when no listed key has an element.

### Sets

- `SADD key member [member ...]` — adds members and returns how many were newly added; duplicates are ignored.
- `SISMEMBER key member` — returns `1` when the member belongs to the set, `0` when it does not or the key is absent.
- `SREM key member [member ...]` — removes members and returns how many were removed; the key is deleted once the set becomes empty.
- `SMEMBERS key` — returns every member as an array (order unspecified); a missing key returns an empty array.
- `SCARD key` — returns the number of members in the set.

### Sorted sets

- `ZADD key score member [score member ...]` — adds members or updates their scores and returns how many members were newly added.
- `ZSCORE key member` — returns the member's score as a bulk string, or a nil bulk string when the key or member is absent.
- `ZCARD key` — returns the number of members in the sorted set.

Rank and range reads, removal, increments, and `ZADD` option flags are not implemented yet.

### Transactions

- `MULTI` — starts queueing; each subsequent command replies `QUEUED`.
- `EXEC` — runs the queue with no other client's commands in between and returns the array of replies. Replies with a nil array when a `WATCH`ed key changed, or with `EXECABORT` when a command failed to queue.
- `DISCARD` — drops the queue and leaves transaction mode.
- `WATCH key [key ...]` — makes the next `EXEC` return a nil array if any watched key is modified.
- `UNWATCH` — clears all watched keys.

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
