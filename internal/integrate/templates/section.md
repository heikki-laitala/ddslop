## ddslop

Before starting a feature, run `ddslop map --format json .` to see the
codebase's layers and the helpers it already shares, and follow them.
Before finishing a code change, start with
`ddslop check --format json --top 10 --diff HEAD .`
(or `--diff` against the base branch) and refactor the duplication it
reports: occurrences marked `"changed": true` are copies your change added
or edited. Prefer reusing existing code over adding another copy. Omit
`--top` to verify all candidates. See the ddslop skill for how to read
candidates and act on them.
