# Contributing

ACRP is a draft. The most useful contributions right now are real cases the specs don't cover well, from any kind of merchant.

## Proposing a spec change

Open an issue that describes the real-world case first: what happened, what the buyer wanted, and where the current spec falls short. A change to the spec should come with:

- the spec text,
- the JSON Schema change, if any,
- a scenario in `examples/scenarios` that shows the new behaviour,
- a conformance check, if the rule applies to every implementation.

## Code

```
make test
make conform
```

Both must pass. Keep `pkg/statemachine` free of I/O, and keep every refusal mapped to an error code from the spec.

## Licensing

By contributing you agree that your contribution is licensed under Apache 2.0.
