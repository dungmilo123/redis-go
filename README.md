[![progress-banner](https://backend.codecrafters.io/progress/redis/5983ce02-a823-474f-8d78-6308558ae605)](https://app.codecrafters.io/users/dungmilo123?r=2qF)

This is a starting point for Go solutions to the
["Build Your Own Redis" Challenge](https://codecrafters.io/challenges/redis).

In this challenge, you'll build a toy Redis clone that's capable of handling
basic commands like `PING`, `SET` and `GET`. Along the way we'll learn about
event loops, the Redis protocol and more.

**Note**: If you're viewing this repo on GitHub, head over to
[codecrafters.io](https://codecrafters.io) to try the challenge.

# Passing the first stage

The entry point for your Redis implementation is in `app/main.go`. Study and
uncomment the relevant code, then run the command below to execute the tests on
our servers:

```sh
codecrafters submit
```

That's all!

# Stage 2 & beyond

Note: This section is for stages 2 and beyond.

1. Ensure you have `go (1.27)` installed locally
1. Run `./your_program.sh` to run your Redis server, which is implemented in
   `app/main.go`.
1. Run `codecrafters submit` to submit your solution to CodeCrafters. Test
   output will be streamed to your terminal.

# Testing

```sh
make test       # unit + integration tests
make race       # tests with the race detector
make vet        # go vet
make fmt-check  # fail if gofmt would change anything
make build      # builds bin/redis-go
make ci         # everything CI runs
```

The Makefile sets `GOTOOLCHAIN=auto`, so Go downloads the toolchain version
that `go.mod` asks for if yours is older. Integration tests start the real
connection handler on a free port and speak raw RESP over TCP. GitHub Actions
(`.github/workflows/ci.yml`) runs the same checks on every push and pull
request, and uploads the Linux binary as an artifact on pushes to the default branch.
