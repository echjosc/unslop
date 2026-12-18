# Verification tools

Reproducible tools agents use to check their work like a user would. Agents use these instead of writing throwaway scripts, which drift.

Add a tool here when you notice agents improvising the same verification twice. Good first tools:

- `screenshot`: open a URL at given widths and save screenshots (for example with Playwright)
- `call`: hit an endpoint with a saved request and print status, headers and body
- `trace`: run a scenario and capture a performance trace or timing numbers

Each tool should:

- run from the repo root with clear arguments and a `--help`
- print evidence a reviewer can read (paths to screenshots, response bodies, numbers)
- exit non-zero when it can't do its job

Treat these as infrastructure: when one breaks, fixing it is real work.
