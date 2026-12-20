# Contracts

A contract defines what "correct" looks like for one kind of building block in this repo: a UI section, a component, an API handler, a CLI command. Agents read the relevant contract before building one, and the reviewer checks against it.

Write one contract per building block type, for example `section.md`, `component.md`, `handler.md`.

A good contract covers:

- **Shape:** the files a building block consists of and where they live
- **Inputs and outputs:** props, request and response types, and where their schemas come from
- **Rules:** what it must and must not do (fetch data? hold state? hard-code values?)
- **Tests:** what every instance must be tested for
- **Changes:** what counts as a breaking change

Keep contracts short and imperative. Anything a check can enforce should also become a check (see the correction ladder in METHOD.md); the contract explains the why.

Only the project owner edits contracts. Agents propose changes in their reports.
