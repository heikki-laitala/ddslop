# ddslop architecture

ddslop finds duplicated code in Go, TypeScript and Rust codebases and proposes
refactoring candidates. It is aimed at "de-slopping" AI-generated code, and
its output is meant to be consumed by coding agents (Claude Code, Codex), not
primarily by humans.

ddslop never rewrites source files. It produces precise, self-contained
candidates; the agent decides and performs the refactoring.

## Goals and non-goals

Goals:

- Find duplication that AI agents typically produce, including code that was
  regenerated rather than copy-pasted.
- Turn raw similarity into actionable refactoring candidates: what to extract
  or reuse, with which parameters, and where to put it.
- Find duplicated *flows* (for example, every endpoint re-implementing the same
  decode, validate, query, respond pipeline), not only duplicated fragments.
- Be fast enough to run on every agent change (diff mode).
- Show agents the conventions a codebase already has (its layers, shared
  helpers and typical features) before they write code, so they do not
  reinvent them (`ddslop map`, planned; see Map layer).

Non-goals:

- Applying refactorings automatically.
- Deciding semantic equivalence with certainty. The tool proposes; the agent
  judges.
- Cross-language duplication (for example, a TypeScript frontend and a Go
  backend sharing validation logic). Each language is analysed on its own.

## How AI code gets duplicated

Humans copy-paste, so human clones are close to identical. Agents regenerate
code, so their duplication is structurally similar but rarely token-identical.
The patterns ddslop targets:

| Pattern | Example | Clone type |
| --- | --- | --- |
| Reinvented helper | new `formatUserName()` next to existing `formatName()` | 3–4 |
| Parallel siblings | `handleCreateUser` vs `handleCreateOrder` | 2–3 |
| Duplicated pipelines | every endpoint re-implements decode → validate → query → respond | flow-level |
| Duplicated types | `UserDTO`, `UserResponse`, `UserData` with the same fields | structural |
| Scattered constants | the same timeout or URL literal in many files | literal |
| Reinvented stdlib | hand-written `contains`, `min`, `chunk`, `retry` | 3–4 |
| Stale versions | `parseConfig` and `parseConfigV2` both present, one unused | 2–3 |

The clone types in the last column are explained in the next section.

## Clone types

Clone research sorts duplicated code into four numbered types, from "exact
copy" to "same behaviour, different code". Each type is harder to detect
than the one before, and needs a different refactoring. ddslop also uses
three extra categories for duplication that is not about function bodies.

All examples below are variations of this Go function:

```go
func sumPositive(nums []int) int {
	total := 0
	for _, n := range nums {
		if n > 0 {
			total += n
		}
	}
	return total
}
```

### Type 1: exact copy

The code is identical except for whitespace, formatting and comments.

```go
func sumPositive(nums []int) int {
	total := 0 // running sum
	for _, n := range nums {
		if n > 0 { total += n }
	}
	return total
}
```

- **Typical cause:** plain copy-paste. Rare in AI code, because agents
  regenerate rather than copy.
- **Detection:** hash the syntax tree; formatting and comments are not part
  of it. Cheap and exact.
- **Refactoring:** delete one copy and call the other (`reuse-existing`).

### Type 2: renamed or parameterised copy

Same structure, but identifiers, literals or types differ.

```go
func sumLarge(amounts []int) int {
	sum := 0
	for _, a := range amounts {
		if a > 100 {
			sum += a
		}
	}
	return sum
}
```

Two kinds of difference matter here:

- **Consistent renaming** (`total` → `sum`, `n` → `a` everywhere). These are
  local naming choices and do not need parameters.
- **Changed literals, types or outer names** (`0` → `100`). These change
  behaviour and become parameters: `sumAbove(nums []int, min int) int`.

- **Typical cause:** parallel siblings such as `handleCreateUser` and
  `handleCreateOrder`, or one agent session adapting another's code.
- **Detection:** hash the syntax tree with identifiers and literals replaced
  by placeholders. Still cheap and exact.
- **Refactoring:** `extract-common` with the changed values as parameters,
  or `reuse-existing` if one copy already takes them as parameters.

### Type 3: near-miss copy

Mostly the same, but statements were added, removed or changed. Usually
combined with type 2 renaming.

```go
func sumPositive(nums []int) int {
	total := 0
	for _, n := range nums {
		if n > 0 {
			log.Printf("adding %d", n)
			total += n
		}
	}
	return total
}
```

- **Typical cause:** the most common AI pattern. An agent rewrites a helper
  from scratch and adds its own logging, checks or error handling.
- **Detection:** hashes no longer match. ddslop compares vectors of node-kind
  counts with LSH to find near matches, then confirms them with tree edit
  distance and a similarity threshold.
- **Refactoring:** harder. The extra statements become optional behaviour (a
  function parameter or an option), or the agent decides the extra statement
  was unnecessary and drops it.

### Type 4: same behaviour, different code

The code does the same thing but is written differently: other control
flow, other library calls, a different algorithm.

```go
func sumPositive(nums []int) int {
	total := 0
	for i := 0; i < len(nums); i++ {
		total += max(nums[i], 0)
	}
	return total
}
```

- **Typical cause:** an agent reinventing a helper it did not know existed,
  or reimplementing standard library functions.
- **Detection:** syntax comparison mostly fails. Partly covered by the
  stdlib catalogue and the flow layer; code embeddings are planned for later.
  Proving true equivalence is undecidable in general, so ddslop only flags
  likely cases and leaves the judgement to the agent.
- **Refactoring:** usually `reuse-existing`: keep the better version.

### Other categories

| Category | What is duplicated | Example | Detected by |
| --- | --- | --- | --- |
| Flow-level | a sequence of steps across several functions | every endpoint does decode → validate → query → respond | flow layer |
| Structural | type declarations | `UserDTO` and `UserResponse` with the same fields | duplicate type detector |
| Literal | constant values | the same constant declared in two services, or a constant's value written out again | constant detectors |
| Simplification | not a copy, but code to remove or flatten | an unused public helper, a wrapper that only forwards, a trait with one implementation | simplification detectors |

### Summary

| Type | What differs | Detection method | Cost | Planned for |
| --- | --- | --- | --- | --- |
| 1 | formatting, comments | syntax tree hash | low | v1 |
| 2 | names, literals, types | normalised syntax tree hash | low | v1 |
| 3 | added, removed or changed statements | LSH + tree edit distance | medium | v1 |
| 4 | the implementation itself | stdlib catalogue, flow layer, embeddings | high | v2 and later |
| Flow-level | which functions, same steps | call graph + slice alignment | high | Go prototype, then v2 |
| Structural | type names | field-name sets | low | built (Rust) |
| Literal | location only | constant and literal index | low | built (Rust) |

## How it works

A run of ddslop goes through five steps:

1. **Read the code.** Every Go, TypeScript and Rust file is parsed into a
   syntax tree. A small adapter per language translates the tree into a
   common vocabulary (identifier, literal, statement, function, ...), so the
   rest of the tool does not care about the language.
2. **Find look-alikes.** Functions and runs of statements are fingerprinted
   with names and values blanked out. Identical fingerprints are exact or
   renamed copies; similar fingerprints (via LSH) are near-copies that are
   then verified properly.
3. **Work out the shared shape.** For each group of look-alikes, ddslop
   lines up the copies and keeps what they have in common as a template. The
   places where they differ become the parameters of a shared function.
4. **Check it is worth it.** It checks what the copies read and write, whether
   they `return` or `break` out early, and where shared code could live. Then
   it decides: reuse an existing copy, extract a new function, delete a dead
   copy, or drop the match as mere shape similarity.
5. **Look at whole flows.** Separately, it starts at each endpoint, follows
   the calls, and compares the resulting paths. Endpoints that walk through
   the same steps point to a missing middleware or generic handler.

Everything ends up as a ranked list of candidates in JSON, with exact file
locations, what differs, and what to do. A coding agent reads the list and
performs the refactoring.

```mermaid
flowchart LR
    code[(Your code)] --> read["1 · Read<br/>parse + adapt"]
    read --> find["2 · Find look-alikes<br/>fingerprints + LSH"]
    find --> shape["3 · Shared shape<br/>template + parameters"]
    shape --> check["4 · Worth it?<br/>reuse / extract / delete / drop"]
    read --> flows["5 · Compare flows<br/>endpoint → calls → steps"]
    check --> out[/Ranked candidates JSON/]
    flows --> out
    out --> agent[Coding agent refactors]
```

## Overview

ddslop works in two complementary layers:

- **Fragment layer (bottom-up):** finds similar functions and statement
  sequences, and works out how they could be unified.
- **Flow layer (top-down):** starts from entry points (for example HTTP
  endpoints), follows the call graph to build execution slices, and aligns
  slices to find duplicated pipelines.

Fragment matches feed the flow layer: an aligned step between two slices is
usually backed by a fragment clone. A third layer, the map layer
(planned), summarises what the other two know about the codebase as a
whole, so agents can follow its conventions before writing code.

```mermaid
flowchart LR
    src[(Source files)]

    subgraph fragment["Fragment layer (bottom-up)"]
        direction LR
        parse[tree-sitter parse] --> adapter[Language adapter]
        adapter --> units[Extract units]
        units --> search[Candidate search]
        search --> unify[Group + anti-unify]
        unify --> refac[Refactorability]
    end

    subgraph flow["Flow layer (top-down)"]
        direction LR
        index[Symbol index] --> cg[Call graph]
        cg --> entry[Entry points]
        entry --> slices[Slice extraction]
        slices --> label[Step labelling]
        label --> align[Slice alignment]
    end

    src --> parse
    src --> index
    refac --> rank[Rank]
    align --> rank
    rank --> report[/"Report (JSON / Markdown)"/]

    unify -. "clones back aligned steps" .-> align
    cg -. "callers, reachability, placement" .-> refac
```

## Fragment layer

### Parsing and language adapters

As built: `internal/lang/syntax` flattens tree-sitter trees for every
language (structure sequence, blanked leaves, blocks of statements, early
returns), and each adapter describes its grammar to it: which node kinds
are names, types and literals, which positions declare names, which node
holds a block's statements, and per-node hooks. Each language prefixes
its node kinds before they become symbols (Rust with nothing, so its
fingerprints predate other languages; Go with `go:`, TypeScript with
`ts:`), so alike-named kinds (identifier, block) never make a Go function
a near miss of a Rust one. Files are indexed by extension (`.rs`, `.go`,
`.ts`, `.tsx`, `.mts`, `.cts`), and each candidate's
`language` is its first file's. The detectors grouping declarations or
functions by a key (types, constants, inlined constants, string kinds,
parameter groups, scopes) run on each language on its own, so a Go and
a TypeScript constant of one name and value are no copies. The Go
adapter (`internal/lang/golang`) extracts functions and methods
(named `Type.Method`, the receiver
without pointer or type arguments); function literals stay part of their
function; `_test.go` files and `testdata/` directories are test code; the
generated-file header rule (`// Code generated ... DO NOT EDIT.`) is
shared. Go's package-level structs and constants feed the same detectors
as Rust's: a multi-name field (`ID, Name string`) or constant
(`a, b = "x", "y"`) gives one entry per name, an embedded field is named
after its type as Go names it, and a constant with an `iota` or implicit
value has none to compare, so it is in no copied group; the package
directory plays the crate's part for inlined constants. Go calls are
recorded too: `f(x)` is a free call, a selector on the method's
receiver (`s.load(x)`) a call on self, one on an
imported package name (`json.Marshal`, aliases and `/vN` suffixes
understood) a path call, and any other selector a method call. The call
graph splits Go names at the dot (`Store.Load`), resolves a package call
to the workspace package of that name, and never guesses for an outside
package. Pass-through wrappers work the same way as in Rust; Go methods
are left out, since they may satisfy an interface. The rule "the
arguments are the parameters, in order, as is or borrowed" lives once in
`syntax.PassesOn`; the per-grammar rest of wrapper detection and of the
grammar hooks (call classification) stays per adapter, marked
`ddslop:ignore` in ddslop's own code: with TypeScript as the third
language, what the three share is their shape, as each changes with its
own grammar (borrows and `Self(x)` in Rust, `&x` and variadics in Go,
arrow and rest parameters in TypeScript). Go functions also
record their parameters (a `context.Context` left out: Go passes it
explicitly and never stores it in a struct, so it is never part of a
parameter object) and their switches on strings (`case "a", "b":`), so
parameter groups and string kinds work for Go; methods are left out of
parameter groups, as they may implement an interface whose signature they
must keep, and so are functions with the parameter and result types of
a function type their package declares outside test code (`type command func(args
[]string, stdout, stderr io.Writer) int`): they are its values, such as a
command table's commands. The whole signature must match, a Context
included, and aliases (`type visit = func(path string)`) count. A type in
another package may only share the spelling of its types, so it dictates
nothing; spellings are compared as written, as parameter groups compare
them, so two files of a package importing different packages under one
name can still be confused. On a 100-file
Go service, every raw group hinged on a Context or an HTTP handler's
dictated signature, so none remain.

Feature flows work for Go too. A generated file's interfaces give the
entry points: Go implements interfaces implicitly, so a method named like
one of a generated interface's methods (an OpenAPI server's
`GetDocument`) is an entry point, where a Rust impl names its trait. In
place of Rust's list of standard-library method names, `goStdMethods`
keeps Go calls such as `w.Header()` on an `http.ResponseWriter` from
being pinned on the code's one `Header` method; on the Go service that
dropped 72 of 795 name-resolved calls that had pointed at the wrong
function. Rust's names (`take`, `len`, `first`) would be unexported in
Go, so a Go method of such a name is its own package's and is guessed
like any other: that resolved one more call on the service (897) and
two on ddslop (1,469). That
service has 37 entry points and no parallel flows: its handlers are thin
and delegate to different services.

Go method calls resolve by type where the code states it. The adapter
records the type of a method call's operand (`unit.Call.Type`) when it
is a parameter or named result, a `var x T`, a variable set from a composite literal
(`x := T{}`, `&T{}`, `var x = T{}`), or an element of a variable so
declared as a slice or array (`for _, u := range units`, `units[i]`,
with `units []T`, `[4]*T` or `...T`), qualified by the file's imports
(`example.com/app/store.DB`), and the fields a call follows from the
receiver, a typed variable or a call's result (`s.cfg.store.Save()`,
`in.Libraries.CrateOf()`, `r.Summary.Health.Limit()` after `r, err :=
check()`, or a variable holding such a chain: `libraries :=
load().Libraries`; `unit.Call.Field`). Each field's type comes from its
struct's declaration (`Decls.FieldTypes`), qualified by its own file's
imports and read in that struct's package; a test file's fields are left
out, and a chain through a field of unknown type, or a struct of another
module, types nothing. Variables keep to their
lexical scope: a block, statement or function literal that declares one
restores the outer one when it ends, an outer variable assigned in a
nested scope is unknown after it (the scope may not have run), though
each branch of an `if` or `switch` starts from the types before the
statement, a variable shadowing the receiver or an imported package
makes calls on it ordinary method calls (type-switch aliases and select
receives included), a type parameter is no type, and a declaration
takes effect
after its value, so `x = x.Reset()` calls `Reset` on the old `x`. Such a call resolves to that type's
method in its package: the directory its import path names under the
`go.mod` whose module path starts it (the longest, for nested modules),
or the `go.mod` above the analysed directory when it is inside a module.
It counts as named, not guessed. A type from outside the repository's
modules (`*sql.DB`, `strings.Builder`) resolves to nothing rather than
to a repository method of the same name; a repository type without the
method, such as an interface, and any type in a repository with no
`go.mod`, fall back to the guess by name.
A variable set from a call (`db, err := store.Open(..)`, or `var db =
store.Open(..)`) and a chained call (`s.Store().Save()`) take the type
of the producing call's result at their position: the adapter records
each function's result types (`Unit.Results`, as operand types are
written) and, on the method call, which call produced the operand
(`unit.Call.From`, `Result`). The graph resolves the producing call
first, then the method on that result type, read in the producing
function's package when written without one. A producing call that does
not resolve, such as a standard-library one, leaves the operand untyped,
unless it is a constructor (`New`, `NewClient`, `Open`, `Dial`,
`Connect`, by Go's convention) of a package outside the repository's
modules (`pool := pgxpool.New(..)`, read through the file's imports):
its value is that package's, and a method on it (`pool.Ping()`)
resolves to nothing, as on a type from outside does, rather than to a
repository `Ping` guessed by name. Any other outside function may
return a value of ours (`cmp.Or(primary, fallback)`, a generic helper),
so a method on its result is still guessed. An import binds the name Go's tools assume for
its package (`github.com/redis/go-redis/v9` is `redis`, `gopkg.in/yaml.v3`
is `yaml`), so a field of type `*redis.Client` is that outside type. On
the Go service this removed three wrong edges into the repository's own
`Ping` methods, and changed no finding. Following field chains past the
receiver's own fields resolved 7 more calls on ddslop's own code (1,454
to 1,461 of 5,143) and turned 11 guesses by name into calls by type; on
the Go service it changed nothing, and no finding changed on either.
Typing the elements of typed slices resolved 3 more there (1,464), and
telling a Go local by its scope (see below) 3 more (1,467), each time
changing nothing on the service.

On the Go service this resolved 882 of 2820 calls (723 before, some of
them guesses): the store package, which handlers and the dashboard reach
through fields, moved from the second layer to the bottom, and the map's
shared helpers went from 1 to 7, all store methods both callers use. It
also let `check` see two parallel flows: ingesting, updating and pushing
a memory run one pipeline (real), and getting and deleting a document
share only a thin handler's shape (arguable). On ddslop, 752 of 3058
(742): `pattern` moved under `codemap`, which calls it. Typing variables
set from a call then resolved 896 calls on the Go service (882) and 779
of 3089 on ddslop (765): the service's `main`, which builds the store
with `pg, err := store.NewPostgres(..)`, joined `api` and the dashboard
as a caller of its shared methods (`CreateAPIKey`, `EnsureTenant`,
`AllTenantIDs`); layers and `check` stayed the same.

Setup-teardown is not built for Go: `defer x.Close()` is Go's own idiom
for it (18 times in that service, 2 in ddslop), and transactions, the
case a closure helper would serve, appear two or three times per
codebase, below the five functions the detector asks for. Nor for
TypeScript, measured on a 590-file Express app and a Next.js monorepo:
a value opened and closed in one function (`pool.connect()` then
`client.release()` in a `finally`) appears a handful of times, and
transactions go through the library's callback (`db.transaction(async tx
=> ...)`), which already is the closure helper.
On a 100-file Go service: 43 candidates and 12.2% duplication, led by an
authentication check in 14 handlers; with declarations, a client package
re-declaring the server's response types (`MemoryItem`, `SearchResponse`,
...) was the main new finding.

The TypeScript adapter (`internal/lang/typescript`) parses `.tsx` files
with the TSX grammar and the others with the TypeScript one, under one
prefix, so a component and a plain function can be copies. Its units are
top-level functions, a class's methods and fields holding a function
(named `Class.member`), and constants holding an arrow function or
function expression (`const load = async () => {}`, named after the
constant, also behind `as`, `satisfies` or parentheses); `export`,
before the declaration or in an export clause (`export { load }`,
`export default save`), makes them public, unless a member is private,
protected or `#named`. A member with a computed name
(`[Symbol.iterator]`) is no unit: code never calls it by name. Nested
functions stay part of their function, and a return in one leaves only
it. `.test` and `.spec` files and `__tests__` directories are test
code, and so are Storybook's `.stories` files, whose exports Storybook
loads;
test runners take their cases as callbacks (`it("...", () => {})`), so
no TypeScript unit is a test case. Declaration files (`.d.ts`) are not
indexed: they hold no code. Module-level declarations feed the type and
constant detectors: an interface or object type
(`type Budget = { ... }`) is a struct of its properties, methods left
out, an interface's bases a field named `extends`
(`extends:Base,Other<T>`), an optional one typed `T|undefined`, so
copies differing in it are shown with that difference, as Rust's
`Option<T>` is; an enum is an enum, an initialiser its variant's payload
(`High = 10`); a union of string literals (`"queued" | "running"`) is an
enum of them, the idiomatic TypeScript enum. A `const` is a constant
only when its value is made of literals and operators (`5 * 60 * 1000`,
`{ retries: 3 } as const`), and not an empty object or array, which is
state to fill (`const cache = {}`, `{} as Cache`): TypeScript binds any
value with `const`, and on Hono and tRPC counting every one reported 140
groups of call results (`const root = createRoot(el)`, one router per
example) where 17 copied values remained. Next.js route options
(`export const dynamic = ...` in page, layout and route files) are left
out: the framework asks every route for them.

TypeScript calls are recorded from the file's imports: an imported
function (`import { verify as check } from "../auth/verify.js"`) is a
path call qualified by its module as written, under its exported name,
and so is one through a namespace import (`db.query`); another plain
name is a free call, a call on `this` a self call, one on a field of
`this` a method call on that field. They resolve by name, and by the
types the code states (below): a free call to the caller's file's
function (a name a file does not import is its own, or a global, unless
the caller declares the name, as a parameter does), a relative import to
the exported function of that name in the file it names, extension or
not, else, with no such file, in its `index` file, as tsc takes `db.ts`
over `db/index.ts` and `./db/`, ending in a slash, as the directory's
`index` alone (a default import is taken under its local
name, which a private function of the module may share), and a self call
to the class's method. A method call on a value whose type the code
states resolves to that class's method: a typed parameter
(`repo: UserRepo`), a constant typed or made with `new`, or a field of
`this` typed by its class (a typed field, one set with `new`, or a
constructor's parameter property, `constructor(private repo: UserRepo)`,
the usual dependency injection), or a field of a typed variable, read
from its interface, object type or class (`deps.repo.find()` with
`deps: ControllerDeps`). Types are written as Go's are, an imported one
qualified by its module (`../store/users.UserRepo`), so the class is the
one that module, or workspace package, declares; a local type is the
file's own class of the name, and one the file does not declare a global
(`Response`, `Map`), whatever class of ours shares its name. On
Excalidraw this resolved 688 more calls (44% of them, from 41%); on tRPC
and Hono a few dozen, and no finding changed. An import of a workspace
package, by its `package.json` name or a subpath of it (`@acme/db`,
`@acme/db/query`), resolves to the exported function of that name
anywhere in the package's directory outside the packages nested in it,
when exactly one is there: its `main` and `exports` often name build
output (`dist/`), and its entry file re-exports the rest, so the
directory is what the name stands for, as a Go package's is. An import
through a path alias (`@/lib/db`) resolves as tsc resolves it, before
the workspace packages: by the `compilerOptions.paths` of the nearest
`tsconfig.json` above the importing file, the exact pattern, else the
wildcard one of the longest prefix (the first declared of two alike), to
the first of its targets that is a file of ours, or a workspace
package's directory, which stands for the package as its name does, or,
with no pattern matching, under its `baseUrl`. Targets are read from the effective
`baseUrl`, else from the directory of the file declaring the paths, so
inherited paths follow a child's own `baseUrl`. The file is JSON with
comments, trailing commas, perhaps a byte order mark and Windows
separators read as slashes, and a relative
`extends`, or each of an array of them in turn, gives what it does not
say itself (a `null` `paths` or `baseUrl` clears what it inherits),
each read with all it extends, through a chain of any
length that ends where a file would extend itself; a package's `extends`
(`@tsconfig/node20`) and `rootDirs` are not read. A solution
`tsconfig.json` that only references others (Vite's, naming
`tsconfig.app.json` and `tsconfig.node.json`) holds none of this
itself: a file reads the first referenced config that covers it, as
tsc decides it (listed in its `files`, or matched by an `include` glob,
brackets in it literal (`src/pages/[id]`), whose wildcards reach no
hidden directory or file, and by no `exclude` glob
for it or a directory above it, a pattern with no wildcard naming a file
or a directory; one with neither covers all of its directory), the configs
a referenced solution references in turn before it, else the
solution's own. On a 1,700-file monorepo whose Vite apps import
through `src/`, this resolved 549 more calls (3,722, from 3,173), and
two directories' shared files, imported back by those below them, came
up as `move-shared-down`. A
relative import, a path alias and a package name resolve through one
`tsfile.Modules`, for calls, whole imports and directory cycles alike.
On a 630-file TypeScript monorepo whose apps import through `@/`, this
resolved 502 more calls (14% of them, from 9%), and its directories'
imports closed two cycles, both real. An outside package's import
(`node:fs`, `lodash`) resolves to nothing, and nor does a method call
on a value of no stated type: JavaScript's own method
names (`map`, `get`, `then`) are too many to tell from the code's.
Wrappers work as in Go, but a function giving a parameter a default
value (`opts = {}`) or taking an optional one (`id?: string`) is no
wrapper: inlined, its callers that leave the argument out would change;
nor is an async function or a generator, whose callers get a promise or
an iterator, not the call's value; class members are left out, as they
may implement an interface, which TypeScript checks by shape. All
TypeScript extensions share one call index, so a `.tsx` component calls
a `.ts` helper. What the call graph needs to know of TypeScript files by
name (which are source, which file an import names) lives in
`internal/lang/tsfile`, which holds no parser, so `flow` links no
grammar. A TypeScript package serves only the analysed code when its
`package.json`, the nearest above a file, is `"private": true`, which
keeps it from being published, as Rust's `publish = false` does; there
an exported function nothing names is unused. Code outside the analysed
source calls some without naming them: a default export, under any name,
though a default class's methods are called by name; Next.js's
functions, by the names it calls (`getStaticProps`, `GET`,
`generateMetadata`, `proxy`, `register`), and Remix's and SvelteKit's
route functions (`loader`, `action`, `load`), anywhere, so a function of
such a name elsewhere is only missed; and every export of a module
another file imports whole (`import * as schema from "./schema"`, as
drizzle takes its schema, or `import("./routes")`), through a path alias
too (`@/db/schema`, matched by the end of a file's path, as only the
project's tsconfig resolves it) or a workspace package's name
(`@acme/db`, every file of that package). Files ddslop does not analyse
but that may import TypeScript (`.js`, `.vue`, `.svelte`, `.astro`,
`.mdx`) are read for the names they mention, and so are configuration
files (`.json`, `.yaml`, `.toml`, `.html`), unreadable ones skipped: a
Vue component calling a composable uses it, and a `serverless.yml`
naming a Lambda handler does. None of these is a wrapper either: the
framework, or
a caller under another name, fixes its signature. A Tauri app's frontend
with no private `package.json` is not internal for its Rust crate's
`publish = false`. On tRPC (52 private packages: its examples and
website), a first measure without these rules gave 15 unused exports,
among them a drizzle schema's relations and a page's `getStaticPaths`;
with them, 6, all named nowhere else (`useMenuState`, `highlightCode`);
none on Excalidraw and Hono, and the wrappers stayed the same. Calls
through an alias only a bundler's configuration declares (Vite's
`resolve.alias`) are not followed, nor method calls on a value of no
stated type or of an interface several classes implement. A
name bound again inside a function (a nested function's parameter, a
`for`-`of` loop's, a `catch` clause's, a destructuring) loses the outer
one's type, and a name a nested function or block binds is that scope's:
the outer name has its own type again after it. A parameter or local
named like an import shadows the import, and `this` in a nested
`function` (not an arrow function) is no class instance. And as module
cycles are found among a Rust crate's modules, TypeScript files in a
crate's directory (a Tauri app's frontend) are none of its modules:
their directories form cycles of their own. On
Hono, Excalidraw and tRPC, 6 wrappers, all passing their parameters on
unchanged; most narrow the types (`createHTTPHandler` calling
`createHandler`). Following workspace packages found 3 more on
Excalidraw, each calling into another of its packages
(`cloneLibraryItems` passing on to `@excalidraw/common`'s `cloneJSON`).

An interface declaring methods is a trait, the contract classes
implement (`class Repo implements IRepo`); one of properties only is a
data shape. A method call on a value of an interface's type resolves to
the method of the one class implementing an interface of that name; with
several, which runs is not known; an interface another extends
(`interface CachedStore extends Store`) counts that one among its
implementations, as every class of it implements both, and so does an
object typed as the interface (`const mem: IRepo = {...}`) or a function
typed to return it that returns an object literal (a factory): an
interface with one class and one of these has two. A function returning
`new PgRepo()` leaves the class the implementation. An unrelated class
named like an interface of ours does not hide the interface.
TypeScript checks interfaces by shape, so a class of the non-test code
that declares every method of an interface implements it without an
`implements` clause: such an interface has a further implementation, no
call through it resolves, and it is not reported. The
interface must be ours: matched by the file declaring it, as an imported
type is, so a call on an outside one (`vscode`'s `Disposable`, the DOM's
`EventListenerObject`) reaches no class of ours that implements it, and
each language's traits are matched on their own. Single-implementation
interfaces are reported as Rust's traits are, except one a test file
names: a test's fake is its second implementation, and TypeScript gives
it without a class (`const fake: IClock = { now: () => 1 }`). On a
dependency-injected TypeScript service with about 120 interfaces, 78 had
one class, tests named 60 of them, and the 18 left, all reported, follow
the code's one-interface-per-repository convention; Excalidraw, tRPC and
Hono have none.

`ddslop map --lang typescript` describes TypeScript by directory (scope
`directories`, as `packages` would read as npm packages): a directory is
a module, as a Go package is, and its layers, breaks, cycles and shared
helpers come from the calls resolved above, workspace packages included.
It records how code checks and wraps errors (see Idioms), and its entry
points are route handlers (see Entry points), so it has idioms and
features too. On Excalidraw (about 4 seconds) the layers follow
its packages, `common` and `math` at the bottom, then `element`,
`excalidraw` and the app, and the shared helpers are what new code
should reuse (`t`, `pointFrom`, `arrayToMap`); on tRPC its examples
share `@trpc/client`'s `httpBatchLink` and `createTRPCClient`, though
only 19% of its calls resolve, most being method chains (`t.router()`)
no types follow.

TypeScript functions record their parameters named by one name, each
with its type as written (`""` when it has none), and their switches on
strings (`case "a":`, quote style normalised as for unions), so
parameter groups and string kinds work for TypeScript. A `this`
parameter only types `this`; destructured and rest parameters (a React
component's props) bind no one name and are left out; class members
are left out of parameter groups, as for Go methods. On Excalidraw: 18
parameter groups, the state a canvas renderer passes along (`appState`,
`element`, `elementsMap`; `context`, `width`, `height`), and the element
types switched on in eight functions; on tRPC, query states
(`"pending"`, `"success"`, `"error"`) switched on in three example
pages. Signatures a framework dictates are not told apart yet: an
Express app writing its handlers inline passes them as callbacks, which
are no units, but named handlers (`export const getUser = (req:
Request, res: Response, next: NextFunction) => ...`) would group, as
Go's HTTP handlers did, once measured. On three open-source
TypeScript codebases (Hono, Excalidraw, tRPC; 95k to 230k lines, 2 to 4
seconds each), the copies found were real: adapters vendored twice, undo
and redo actions, per-shape geometry.

All three languages are parsed with tree-sitter
(`github.com/tree-sitter/go-tree-sitter` plus the Go, TypeScript/TSX and Rust
grammars). This requires cgo.

Algorithms are written once against a language-neutral view. Each language
provides a thin adapter that maps tree-sitter node kinds to roles:

- identifier, literal, type reference
- statement, block, function/method, closure
- control-flow exits: `return`, `break`, `continue`, `?` (Rust), `throw`
- variable declaration and assignment (for scope analysis)
- nodes to ignore (comments, attributes, decorators as configured)

Adding a language means writing an adapter, not new algorithms.

```mermaid
flowchart TB
    subgraph adapters["Language adapters"]
        direction LR
        goA[Go adapter]
        tsA[TypeScript / TSX adapter]
        rsA[Rust adapter]
    end

    ts[tree-sitter syntax trees] --> adapters
    adapters --> view["Language-neutral view<br/>(identifier, literal, type, statement,<br/>block, function, exit, declaration)"]
    view --> algos["Shared algorithms<br/>(hashing, LSH, anti-unification,<br/>scope analysis, scoring)"]
```

### Units of comparison

- Whole functions and methods.
- Contiguous statement sequences inside blocks (block clones), found as
  maximal repeats by the suffix array (see Candidate search) rather than by
  fixed sliding windows, so each copied region is reported once at its full
  length. Most copy-paste lives here, not at whole function level.
- Type declarations (structs, interfaces, type aliases), handled by a separate
  detector (see below).

### Candidate search

Comparing every pair of units is quadratic, so candidates are found by
hashing. Because agents regenerate rather than copy, fuzzy (type 3) matching
is part of the first version, not an extension. Candidate search has five
stages:

1. **Canonicalisation.** Before hashing, each adapter rewrites equivalent
   forms into one canonical form: `i++` and `i += 1`, operand order of
   commutative operators, inverted `if`/early-return, range and index loops
   where safe. Many near copies become exact copies here, and fall into the
   cheap path.
2. **Exact hashing of whole units (types 1–2).** Hash each function's
   canonical syntax tree with identifiers and literals replaced by
   placeholders. Functions sharing a hash are candidate clones. Linear in code
   size.
3. **Maximal repeats of statements with a suffix array (types 1–2,
   block clones).** Borrowed from `dupl`, but over statements rather than
   node kinds. Each statement of every block becomes one symbol identifying
   its structure (the hash of its structure sequence), each block a run of
   such symbols ended by a unique separator. A suffix array plus LCP array
   over the concatenation yields every maximal repeated run in O(n log n),
   at any length and without overlapping windows. Because the symbols are
   whole statements and separators are unique, repeats consist of complete
   statements and never cross blocks, so exact repeats need no snapping,
   and the sequence is about a hundred thousand statements rather than
   millions of symbols. `dupl` uses a suffix tree; a suffix array gives the
   same repeats at a fraction of the memory. Go's `index/suffixarray` does
   not expose the array or LCP, so ddslop builds its own (prefix doubling
   plus Kasai's LCP algorithm).

   Repeats are then filtered: overlapping occurrences in one block are
   dropped; a run is skipped when its occurrences sit in distinct functions
   already reported together (a function clone group, or a near-miss family
   including its members' exact and renamed copies), or when at least half
   of every occurrence lies inside block clones kept before it (larger
   ones come first), so a nested block of a copied run, or a guard copied
   in twenty places that ten of them extend by one statement, is not
   reported again. A long run merely containing a reported one is still
   new. A run repeated inside one function is always reported. Only names
   declared inside the run count as local renames; names declared outside
   it, even in the same function, become parameters of the extracted
   helper. Extracting a helper costs more than calling an existing
   function, so block clones need `--min-block-nodes` (default 100, never
   below `--min-nodes`): on a 735k-line Rust codebase, block clones from 100
   nodes up were clearly worth fixing, while most smaller ones were 3-5
   line repeats. A smaller block is still reported when it is copied often:
   at least 25 nodes and 3 lines, and its copies duplicate 400 nodes or
   more in all (as much as a 100-node block in five places). There these
   were shared code worth a helper, such as a 46-node connection guard in
   27 methods; below 400 they were mostly two or three copies of ordinary
   statements. The line minimum came from a second, 188k-line codebase,
   where two-line idioms (clone a handle and open a transaction, 47 times)
   ranked first: on both, every frequent block of one or two lines was an
   idiom a helper call would not shorten (14 in all), and every one from
   three lines on was a guard or lookup worth extracting.
4. **MinHash + LSH over structure-sequence shingles (type 3).** Each unit's
   syntax tree is flattened in pre-order into a structure sequence: a symbol
   per node kind, a close symbol after each node's children, and a symbol
   per blanked-out leaf kind. Edit distance on such a bracketed sequence
   closely tracks tree edit distance and is far simpler to compute. Each
   unit is broken into shingles of 4 consecutive symbols; a MinHash
   signature (128 hashes, computed while indexing) estimates the Jaccard
   similarity of two units' shingle sets, and LSH banding (16 bands × 8
   rows, threshold ≈ 0.7) only proposes units likely to be similar. Shingles
   of 4 rather than 8 symbols keep a pair with one inserted statement well
   above the threshold. This replaces both pq-grams and DECKARD-style
   node-count vectors, which ignore order.
5. **Winnowing (near-miss partial matches).** MinHash compares whole units,
   and the suffix array only finds exact repeats, but agents often embed a
   slightly modified copied block inside a larger, unrelated function.
   Winnowing (the MOSS algorithm) keeps a guaranteed-representative sample of
   token fingerprints per file. Matching fingerprints locate shared regions
   regardless of the surrounding code; those regions become statement-run
   candidates.

**Snapping to syntax units.** Also borrowed from `dupl`. A shared region
from stage 5 rarely starts and ends on statement boundaries (stage 3
repeats always do, since their symbols are whole statements). Each region
is trimmed to the largest sequence of *complete*
sibling statements (or a whole function) it covers; whatever is left after
trimming is discarded if it falls below the minimum size. Without this step,
ddslop would suggest extracting half an `if` block.

**Size in syntax nodes, not lines.** Every size threshold is measured in
syntax tree nodes (`--min-nodes`), which formatting cannot change; line
counts are used only for display and for the "lines saved" part of the
score. This is how `dupl` measures size too.

What ddslop deliberately does *not* copy from `dupl`: it ignores identifier
and literal values completely, so two blocks with the same shape but
unrelated meaning match. ddslop also normalises values for matching, but
anti-unification and scoring then look at the actual values, and candidates
whose differences are too many to be parameters are dropped.

Every candidate pair is then **verified**, in parallel, run only on the
pairs LSH proposes:

- **Similarity** is `2·LCS/(len(a) + len(b))` of the two structure
  sequences, computed with Myers' diff algorithm bounded by the threshold,
  so dissimilar pairs stop early. Pairs whose lengths alone rule out the
  threshold are rejected without aligning. `--min-similarity` (default
  0.8) sets the threshold.
- **Value-anchored alignment.** Code often repeats one statement structure,
  so many alignments are equally long and a structural one may pair the
  wrong statements. The matches are therefore anchored on equal names and
  values (in order); between anchors, the tail of the previous anchor's
  line and the head of the next anchor's line are matched first, and the
  rest is aligned on structure, which pairs renamed and changed values.
- **Value agreement.** The share of aligned names and values that are equal
  or consistent local renames must be at least 0.7. Measured on a
  735k-line Rust codebase, pairs from 0.7 up were real copies, while pairs
  below 0.4 were unrelated code sharing common Rust structure (match tables,
  `Default` and `Display` impls). Without this filter, structure alone
  reported thousands of such pairs.

The alignment gives the differences (values at aligned positions) and the
unmatched lines (code without a counterpart), which is what anti-unification
needs next.

**Near-miss families.** Verified pairs are clustered: the function with
the most near-miss edges anchors its neighbours, so every member is a
verified near miss of its anchor, and leftovers pair with their heaviest
neighbour. One shape is represented by one function, so a group of exact
copies takes part once. A family is reported as one candidate. On the same
codebase this turned 3,883 near-miss pairs into 504 candidates.

**Size floor for near misses.** Small functions often share Rust's usual
shape (a `match` writing messages, a one-line delegation) without being
copies, and the agreement filter cannot tell them apart. A hand audit on
a large Rust codebase of 5 random near misses found 3 false and 1 trivial
one, all with 61-119 nodes, while every real near miss checked had 220
nodes or more. Near misses therefore need `--min-near-nodes` (default 150,
never below `--min-nodes`). A fresh audit of 8 random near misses after
the change found 5 worth fixing, 3 marginal and none false; near-miss
families on that codebase dropped from 502 to 208.

Partial-region verification (Smith-Waterman for winnowing regions) comes
with winnowing.

File-level fuzzy hashes such as ssdeep or TLSH are deliberately not used:
they work on raw bytes, which is too coarse and too sensitive to formatting
for source code.

```mermaid
flowchart LR
    units[Units] --> canon[Canonicalise]
    canon --> hash[Exact hash of functions]
    canon --> seq[Serialised node sequence]
    seq --> sa[Suffix array + LCP over statement symbols]
    sa --> repeats{Maximal repeats?}
    canon --> pq[4-symbol shingles of structure sequence]
    pq --> mh[MinHash signature]
    mh --> lsh{"Same LSH band?<br/>(≈ 0.7)"}
    tokens[Token stream per file] --> win[Winnowing fingerprints]
    win --> regions{Shared regions?}
    repeats -- yes --> blocks[Block clones]
    regions -- yes --> snap
    hash -- same hash --> pairs[Candidate pairs]
    snap -- "near-miss region" --> verify
    lsh -- yes --> verify{"Verify<br/>bounded Myers +<br/>value agreement"}
    verify -- "≥ min-similarity,<br/>agreement ≥ 0.7" --> fam[Near-miss families]
    verify -- below --> drop[Discard]
    pairs --> groups[Clone groups]
```

### Grouping and anti-unification

Verified pairs are clustered into clone groups of N occurrences. For each
group, ddslop computes the **anti-unifier**: the most specific syntax tree
template shared by all occurrences, with *holes* where they differ.

- The template is the body of the proposed shared function.
- The holes become the `differences` in the output and, after
  classification, the parameters.

```mermaid
flowchart TB
    a["Occurrence A<br/>row := db.Get('users', userID)<br/>if row == nil { return ErrNotFound }"]
    b["Occurrence B<br/>row := db.Get('orders', orderID)<br/>if row == nil { return ErrNotFound }"]
    a --> au[Anti-unify]
    b --> au
    au --> t["Template<br/>row := db.Get(H1, H2)<br/>if row == nil { return ErrNotFound }"]
    t --> h1["H1: 'users' or 'orders'<br/>literal → value parameter"]
    t --> h2["H2: userID or orderID<br/>outer variable → value parameter"]
```

Hole classification:

| Hole | Meaning | Becomes |
| --- | --- | --- |
| Identifier renamed consistently within each occurrence | local naming difference | nothing (local variable) |
| Literal or expression | varying value | value parameter |
| Type | varying type | generic type parameter |
| Call or statement | varying behaviour | function parameter (higher cost) |

### Refactorability analysis

Similarity alone is not enough; ddslop checks whether a group can actually be
unified:

- **Inputs and outputs.** Variables read but defined outside the fragment
  become inputs. Variables written inside and used after it become outputs:
  multiple return values in Go, a tuple in Rust, an object in TypeScript.
- **Control-flow escapes.** `return`, `break`, `continue`, `?` or `throw`
  leaving the fragment make extraction harder. The candidate is penalised or
  the suggestion includes a status-return pattern.
- **Receivers and methods.** Occurrences on different receiver types suggest
  an interface (Go), trait (Rust) or generic (TypeScript).
- **Placement.** The shared code goes in the nearest package or module
  visible to every occurrence; Rust crate boundaries and visibility are
  checked.

### Suggestion kinds

```mermaid
flowchart TB
    g[Clone group] --> dead{"An occurrence has<br/>no callers?"}
    dead -- yes --> del[delete-dead]
    dead -- no --> canon{"One occurrence is<br/>established?"}
    canon -- yes --> reuse[reuse-existing]
    canon -- no --> worth{"Score above<br/>threshold?"}
    worth -- yes --> ext[extract-common]
    worth -- no --> skip[Drop: shape similarity only]
```

"Established" means older, more callers, or outside the diff.

- `reuse-existing`: one occurrence is the established version (older, more
  callers, outside the diff). Replace the others with calls to it. This is
  the most common and cheapest fix for AI duplication.
- `extract-common`: no occurrence is canonical. Extract a new shared function
  from the template.
- `delete-dead`: a public function nothing uses (see below). Delete it.
- `restrict-visibility`: a public function or constant only its own
  library uses (see below). Make it `pub(crate)`, unexport it in Go, or
  remove `export` in TypeScript.
- `extract-pipeline`: produced by the flow layer (see below).
- `inline-wrapper`: a function that only forwards its parameters; call
  its target directly.
- `remove-trait`: a trait with one implementation; make its methods the
  type's own.

As built, `reuse-existing` and `extract-common` follow from the
differences (a candidate with parameters is `extract-common`), and the
other actions belong to one candidate kind each.

### Scoring

Each candidate is scored as lines saved times occurrences, minus a cost per
parameter, function parameter and control-flow complication. Candidates
needing many parameters to save few lines are shape similarity rather than
duplication, and are dropped below a threshold.

### Noise filtering

- Generated code. A file is generated when its leading comment block (the
  comments before the first line of code) contains `@generated` or "do not
  edit", a comment starting with "Generated by" or "Code generated", or
  one saying the file is or was generated ("This file is auto-generated by
  @hey-api/openapi-ts"; on tRPC that marks 192 files and takes duplication
  from 22.8% to 3.8%). Only the header counts, so a generator's own
  source, which mentions these phrases in templates, is still analysed.
  Skipped files are counted in the summary (`generated_files`). Configured
  paths come later.
- Known idioms per language (for example Go's `if err != nil { return err }`).
- Fragments below a minimum size, measured in syntax nodes (`--min-nodes`).
- Candidates that would be mostly parameters: fewer than 20 nodes per
  parameter. Extracting them would turn most of the body into arguments;
  the copies share a shape, not logic. On a large Rust codebase every
  audited real target had 24 or more nodes per parameter, while `Debug` and
  `Display` impls, match tables mapping variants to different strings, and
  same-shaped one-line delegations had 12.7-19.8. The rule dropped 41
  candidates there and kept all 12 audited real targets.
- Test code is skipped by default and counted in the summary (`test_units`);
  `--tests` includes it. In Rust, test code is a function with a test
  attribute (`#[test]`, `#[tokio::test]`, `#[rstest]`, `#[test_case]`), a
  function, `impl` block or struct marked `#[cfg(test)]`, a function in
  a `#[cfg(test)]` module, a function in a `tests/` or
  `benches/` directory or a `tests.rs` module, or a function in the file
  of an out-of-line test module declared in its parent
  (`#[cfg(test)] mod real_store;`) and in that module's submodules.
  a large Rust codebase has 124 such declarations. Without `--tests`, test
  code is still checked for one thing: helpers copied between test files.
  A test helper is test code that is no test case (`Unit.TestCase`: a
  function with a test attribute, or Go's `TestXxx`, `BenchmarkXxx`,
  `FuzzXxx` and `ExampleXxx` in a test file), such as a fixture, a fake's
  method or a builder; exact and renamed copies of one in at least two
  files are reported at 80 nodes (`minTestHelperNodes`, or `--min-nodes`
  when larger), and the helpers count as analysed code in the health
  figures. Test cases,
  near misses, blocks and constants stay out, as tests repeat on purpose.
  Measured on a 739k-line Rust workspace: 297 groups of helper copies at
  50 nodes, the smallest mostly one-line fakes and accessors, and 156 at
  80, 124 of them across files, such as a 33-line event builder in three test files and one
  fixture in three crates' test support; with everything in test code
  checked (`--tests`) it reports about 3,300 candidates against 819.
  ddslop itself had four JSON decoders repeating one in its tests.

### Additional detectors

These work on declarations other than functions, which the Rust adapter
collects in the same pass as the units: structs with named fields,
module-level `const` and `static` items, trait declarations, trait impls
and the names of all declared types. Each was measured on a 735k-line
Rust codebase before it was built.

- **Duplicate types** (`duplicate-type`): structs declaring the same field
  names, in any order, with three fields or more. Field types that differ
  are listed as differences, so the usual parameter rule applies: a pair
  that differs in most of its types is dropped as shape similarity. Two
  fields matched mostly by coincidence (host and port); from three fields
  on, 31 candidates remained, mostly one type copied into several
  services, or a wire type mirroring a domain type. A second, 188k-line
  codebase refined the rule: three-field structs must match in the types
  of fields holding scalars or strings (`{id, name, count}` with `i64`
  and `usize` was a coincidence, a timestamp held as a `String` a view),
  while a field of the code's own types may differ (`Receipt { operation,
  operation_id, result }` around different results is one generic
  struct), and a
  struct another one names in `#[serde(try_from = "...")]`, `from` or
  `into` is left out, since validating an authored form into a checked
  type is a deliberate second type.
- **Duplicate enums** (also `duplicate-type`): enums declaring the same
  variants, names and payloads, in any order. Measured on both codebases:
  three or more shared variants, or two with payloads, were one type
  declared again (a sandbox state and a run status with the same seven
  states; one error enum per module with the same failures, such as
  `Environment` in four places); two bare variants (`Bind`, `Volume`)
  were coincidences unless the enums also shared their name. 4 and 29
  groups.
- **Duplicate constants** (`duplicate-constant`): constants declared with
  the same name and value. The same value alone is no evidence (64 and
  1000 are everywhere); the same name too means a copy. Macro values
  (`include_str!("x")` means a different file per crate) and `const _`
  assertions are left out. 63 candidates, such as a size limit declared
  in two services.
- **Inlined constants** (`inlined-constant`): a string literal repeating
  the value of a string constant of the same crate, with the constant as
  the candidate's `target`. Repeated literals in general were noise (JSON
  keys, Redis commands); a literal matching a named constant is the
  constant's meaning written out again. Short plain words (`"status"`,
  `"model"`) still matched unrelated keys, so a value needs 10 characters
  or anything besides letters, digits and underscores, and at least one
  letter: `"*"`, `"/"` and `"1.5"` mean something different wherever they
  are written. 41 candidates, such as a Redis field name the code writes
  out 25 times next to its constant.
- **Stdlib reinvention** (planned): a small, curated catalogue of patterns
  per language (for example, a loop returning true on match →
  `slices.Contains`).

### Simplification detectors

`internal/simplify` reports code that is not a copy but can be removed or
flattened, the other half of cleaning up generated code:

- **Dead code** (`dead-code`, `delete-dead`): a public function or
  constant whose name appears nowhere but in its own declaration. Every identifier-like word of
  every source file is counted, comments, strings, macros, generated and
  test files included, so a name mentioned anywhere (a call, a `use`, a
  `#[serde(default = "f")]`, a doc link) counts as used; this is
  conservative and needs no name resolution. The compiler already reports
  private functions, and it found none there; what it cannot see is a
  public function of a workspace library, so only those are reported, and
  only in crates that are not published (`publish = false`, directly or
  through `publish.workspace = true`): a published crate's public items
  are its API. Trait methods and functions with attributes that may call
  them from outside (`#[no_mangle]`, `#[tokio::main]`, route macros; lint,
  inline, doc, cfg and tracing attributes do not count) are left out. 6
  candidates, each verified with grep. A constant is judged as a function
  is: a Rust `pub const` or `pub static` outside an `impl`, an exported Go
  constant, or an exported TypeScript constant (those of literal values,
  the only ones recorded) but one a framework reads by name (`metadata`,
  `prerender`). A constant whose lines cannot be deleted alone is left
  out (`unit.Const.Inseparable`): one of a Go group giving values by
  position (`iota`, or an implicit value anywhere in the group), whose
  deletion would change the others' values, or one declared with others
  (`const a, b = 1, 2`, `export const a = 1, b = 2`).
  In Go, public means exported, and
  a package serves only the analysed code when it sits under an
  `internal` directory (which the go tool forbids importing from outside)
  or is a `package main` declaring `func main` (one without it builds a
  plugin, whose host looks its exported names up). Go methods are left
  out like trait methods, since any method may satisfy an interface
  without its name being written
  (`ServeHTTP`, `Error`); the unit model calls both "via interface". `main`
  and `init` are called by the runtime. On a 100-file Go service, the one
  exported function nobody mentioned was in a generated file, so none.
- **Too public** (`too-public`, `restrict-visibility`): a `pub` function,
  constant or static of an unpublished crate's library that only the
  library names, which can be `pub(crate)`. It is counted with the same
  words as dead code: the name appears more than once in the library's
  files (once is dead code) and nowhere else, so no other crate, test,
  benchmark, example or binary names it. The library's files are its root
  file's module tree, so the modules a binary declares (from
  `src/main.rs`, or a `[[bin]]` path under `src/`) are outside it, and
  each library counts on its own, even when two have the same name. Code
  outside the library also reaches it from the library's own files:
  through its doc tests and its `#[macro_export]` macros, which other
  crates compile, and through a `pub use`, which re-exports it; their
  words count as outside, in generated files too. A glob (`pub use
  shapes::*`) re-exports a whole local module, so its items, and those of
  the modules inside it, stay `pub`; the glob's path is resolved from the
  module declaring it (`crate::`, `self::`, `super::` or a name it
  imports); a path into an inline module keeps that module whole, and one
  that leaves the crate's modules keeps nothing. Doc tests are the code
  blocks, fenced or indented, of `///` and `//!` lines, of `/** */` and
  `/*! */` comments, of `#[doc = "..."]` attributes and of the files a
  `#[doc = include_str!(...)]` attribute includes, such as a README. Of
  the library's words, at least one must use the name in code every build
  compiles: not in a comment, a string literal, a test, an item under a
  `#[cfg]`, a file under a `#![cfg]` or the file of a module declared
  under a `#[cfg]` or a `#[cfg_attr(..., path = ...)]` (`unit.Reach`);
  otherwise `pub(crate)` would make the compiler report the item unused in
  some builds, as `pub` does not. A declaration is no use either: two
  modules may each declare a constant of the name, or two types a method.
  The walk places a `#[path]` file's modules beside it, as a `mod.rs`'s,
  and a module declared out of line inside inline modules under their
  names (`mod holder { mod held; }` is `holder/held.rs`); one it cannot
  place, under a `#[cfg]` or a `#[path]` inside an inline module, counts
  as outside. Which items re-exports expose is checked against the
  compiler: an opt-in test (`make oracle-rust`) generates crates whose modules
  are all `pub(crate)`, with random re-exports (globs, named, aliases,
  chains, `self::`, `super::`, `crate::`, inline and `#[path]` modules),
  and fails when too-public reports an item rustc's `unreachable_pub`
  lint finds reachable. Its first run found both placing gaps above,
  which ten review rounds had missed. Trait methods and functions called from
  outside the source are left out as for dead code (an impl block's
  attributes count too: `#[wasm_bindgen] impl`), and so are crates without
  a library (a binary's `pub` items are never seen outside it). Associated
  constants are left out. No types: a type must stay `pub` while a `pub`
  signature names it.
  In Go, the library is a package under `internal/`, which serves only
  the analysed code: its directory's files, but not those of its external
  tests (`package text_test` in a `_test.go` file), a package of their
  own whose use keeps a name exported. A `package main` is left out,
  unlike for dead code: any may also be built as a plugin, whose host
  looks its exported names up. An exported function or constant (an
  `iota` one too) only its own package names can be unexported. The
  words of its comments, of its own tests (`_test.go`) and of files with
  build constraints (`//go:build`, a `_linux` or `_amd64` file name) are
  optional (`golang.Reach`), so a name only they use besides is not
  reported, and a declaration is no use, as in Rust. Methods are left
  out, as they may satisfy an interface, and so are functions code
  outside the Go source calls by name (a cgo `//export`, a
  `//go:linkname`). Unexporting is a rename: the lower case name may
  already be taken (`MaxRetries` beside a `maxRetries` variable), and another is
  then needed. On a 100-file Go service, 12 candidates; unexporting all
  of them (one under another name) built, vetted and compiled the tests
  cleanly. On ddslop itself, 7, which it unexports. The suggestions are
  checked against the compiler: an opt-in test (`make oracle-go`)
  generates modules whose internal packages export functions, constants
  and iota groups used at random (from the package, a constrained file, its
  own and its external tests, another package, `package main`, a
  comment), unexports what too-public reports and deletes what dead code
  reports, and fails unless `go vet` still accepts the module, tests
  included, for linux, windows and darwin.
  In TypeScript, the library is one file of a private package (see dead
  code), and the suggestion is to remove `export`: a module's scope is its
  file. A file another file imports whole (`import * as`, `import()`) is
  left out, and so are default and framework exports, as for dead code.
  The words of an export clause (`export { load }`), of comments and of
  strings are no use, so a name a clause exports is reported too; remove
  it from the clause. Neither is the name of an overload or an interface
  method signature, which declares it. A clause that renames a name
  (`export { load as fetch }`) exports it under another name, which is
  left out as a default export is. Class methods are left out: their
  visibility is the class's. As for Go, an opt-in test (`make oracle-ts`)
  applies too-public's and dead code's suggestions to generated private
  packages (exports used from their file, an import, a namespace import, an
  `export *` barrel, an aliased re-export, a test file or a comment) and
  fails unless `tsc`, strict and with `noUnusedLocals`, still accepts them.
- **Pass-through wrappers** (`pass-through`, `inline-wrapper`): a function
  whose body is one call, possibly awaited, passing its parameters on in
  order, as is or borrowed. Constructors (`Self(x)`), delegation to a field
  (`self.inner.get(x)`) and trait methods are not wrappers. The callee is
  resolved through the call graph and becomes the `target`; a wrapper
  around a library function (`serde_json::to_string`) gives it a domain
  name and is left out, and so is a call the graph resolves back to the
  wrapper itself (`super::f` from `f`). 15 candidates. Wrappers that fix a
  generic type parameter of their target are deliberate; the skill tells
  agents to keep them.
- **Single-implementation traits** (`single-impl-trait`, `remove-trait`):
  a trait declared once and implemented once, for a type the code declares
  itself. Left out: traits a test double also implements (the reason the
  trait exists), extension traits on foreign types, blanket impls, and
  public traits of published crates. 3 of 71 traits.

A further idea, generic parameters only ever instantiated with one type,
needs type inference and is not planned.

### Pattern proposals

Some repeated code is a missing idiom rather than a missing helper. A
pattern detector is a fixed rule over evidence ddslop already has
(copied blocks and their positions, the call graph, declarations); a
match names the idiom in `suggestion.pattern`, the Rust form first, and
its Gang of Four counterpart in `suggestion.gof`. No model is involved:
the same code always gives the same proposal, and the agent judges
whether it fits. Pattern proposals are `check`'s side of the map's
concerns (see Map layer, Concerns): the map describes the same evidence,
and its fallback idiom for a concern is the proposal's pattern.

- **Shared preamble** (`shared-preamble`, `extract-preamble`, pattern
  `extractor`, GoF Chain of Responsibility): a copied block that holds
  the first early return (a `return` or a `let ... else`) of at least 5
  functions, with statements after it. Setup before it is allowed
  (tracing, a page title, parsing the query), so a sign-in check after two
  to five such statements still counts. A block clone that is a preamble
  is reported as one, not twice. Measured on both codebases: openings
  that return early were sign-in, credential, permission and readiness
  checks (7 candidates, all real), while openings whose only exit was a
  `?` were setup (acquire a lease, run a query), and those without an
  exit were matches, view templates and closures. A whole function body
  is a copied function, not a preamble.

- **Setup and teardown** (`setup-teardown`, `extract-scope`, pattern
  `closure-helper`, GoF Template Method): at least 5 functions that bind a
  value from a call in one of their first three statements and, in one of
  their last three, call a closing method on it (`commit`, `rollback`,
  `close`, `release`, `finish`, `shutdown`, `abort`) or drop it, grouped
  by the producing call and the closing method. A looser rule (any value
  used again at the end) matched vectors filled in a loop and hashers;
  requiring a closing method left only scopes: a transaction begun and
  committed in 57 functions of the 188k-line codebase, and on the 735k-line
  one a pool lease acquired and released in 15 and a transaction in 6.

- **Strings used as kinds** (`string-kinds`, `introduce-enum`, pattern
  `enum`; no GoF counterpart, Fowler's "replace type code"): matches with
  at least 3 string literals among their arm patterns (guards are not
  patterns), grouped by their set of literals, kept when 3 or more
  functions match the same set. Sets matched in two functions were mostly
  a parser and its inverse or external values (HTTP statuses, MIME types,
  API paths); from three on they were outcomes and states passed around as
  strings: an answer's "committed", "refused", "replayed" interpreted in
  seven functions, refund outcomes in four. One set already had an enum
  that two functions parsed the strings into separately; the skill tells
  agents to reuse an existing enum.

- **Parameter groups** (`parameter-group`, `introduce-parameter-object`,
  pattern `parameter-object`; Fowler's "introduce parameter object"): the
  same parameters, names and types, taken by at least 4 functions, at
  least 3 of them. Trait methods are left out, since the trait dictates
  their parameters, and so are Go functions whose parameter and result
  types are those of a function type their package declares, its values. For each
  set of functions sharing 3 parameters, the group is everything they
  share, so no group repeats inside a larger one taken by the same
  functions; then groups sharing 2 parameters are one
  concept, represented by the largest (an ingest context taken as four
  overlapping groups of three or four of its fields). The candidate lists
  the parameters in `values`. Measured: 32 and 60 raw groups became 15
  and 26, led by an ingest context in 12 functions, a worker context in 9
  and a namespace handle with its database in 15; signatures a framework
  dictates and recursion helpers threading state remain for the agent to
  judge.

Not built, from the same measurement: repeated error conversions as
`impl From`. The repeated `.map_err` calls mostly go through helpers
the code already names (`db`, `unavailable`, `store`), each choosing which
variant to produce; replacing them with `From` is correct only when a
source error type always maps to one variant, which ddslop cannot see
without types.

## Flow layer

### Symbol index and call graph

Tree-sitter gives syntax but not name resolution, so method calls through
interfaces, traits and closures cannot be resolved reliably from syntax
alone. ddslop must still work as a single standalone binary, so the call
graph comes from the best source available, in this order:

1. **SCIP index, if provided** (`--scip index.scip`). SCIP gives definitions
   and references in one format for all three languages. ddslop only *reads*
   an index; it never runs an indexer. Projects that want precise flows add
   one CI step before ddslop:
   - Go: `scip-go`
   - TypeScript: `scip-typescript`
   - Rust: `rust-analyzer scip`
2. **Go: `golang.org/x/tools` in-process.** `go/packages` plus the VTA call
   graph gives precise results without an external indexer. It needs the Go
   toolchain on `PATH` (it runs `go list`), which any CI building a Go
   project already has. If loading fails, ddslop falls back to step 3.
3. **Name-based approximation from tree-sitter** for everything else.

As built for Rust (name-based; no SCIP or rust-analyzer yet): the adapter
records each function's calls (free `foo()`, path `Type::foo()`, method
`x.foo()`, with `self` receivers marked) and, for trait impls, the trait.
Resolution is conservative: an ambiguous call stays unresolved rather
than linking to every candidate, because a wrong edge pollutes every slice
that crosses it.

- A bare call `foo()` to a name the caller declares itself (a closure or
  function value, `let unsigned = |v| ...`) is not a function call,
  except the caller's own name: `walk()` in `walk` recurses, and
  `CrateOf()` in the method `Libraries.CrateOf` calls the function of
  that name, unless a local of the name shadows it. In Go, which the
  Go adapter tells by the scopes open at the call (`unit.Call.Local`),
  a name is local only where a variable of it is in scope: one declared
  in an inner block (`if params := params(n); ...`), or by the call's own
  statement (`manifest := manifest(root, dir)`), leaves the package's
  function callable elsewhere. Otherwise it
  prefers the caller's file, then a unique function in its crate. It
  leaves the crate only through a `use` import, and only into a
  workspace crate (aliases followed); an import from an outside crate
  such as `tokio` is never resolved to a repository function.
- `Type::f` matches methods of `Type` (generics ignored), `Self::f` the
  caller's type. Other paths fall back to free functions only when the
  qualifier is a module (lower case), so `Utc::now()` does not resolve to
  a repository function named `now`; a module path naming a workspace
  crate (`acme_auth::verify_token`) resolves into that crate, and one
  rooted in `crate`, `self`, `super` or one of the caller's crate's
  modules into the caller's crate: a relative root names a child of the
  caller's module (from the crate root, `bar` only when `src/bar.rs`
  exists, not `src/foo/bar.rs`), by the module paths of the crate's
  files. The adapter
  writes a root imported where the call is (`use crate::util as
  helpers`) as its import's path. Any other root is an outside crate's:
  `std::fs::read` never resolves to the crate's own `read`. Before that
  rule, such calls linked modules that never call each other. Of the
  free functions with the called name, the one in the module the path
  names wins (`crate::store::endpoint` is `store.rs`'s `endpoint`, not
  `config.rs`'s, and so is `acme::store::endpoint` from the crate's own
  binary or tests, its own name rooting the path as `crate::` does); a
  function the module's own scope imports by name
  from another crate (`pub use acme_tls::provider`, a crate root's from
  `lib.rs` before `main.rs` but a root file's own for a call written
  there, `main.rs` or a target's a manifest places,
  a root or item alias the module imports read through its imports)
  is that crate's, in the module the path names
  (`acme_tls::api::provider`) first, or none for an outside crate's,
  and so is one in a module the path goes through that the module
  imports from another crate rather than declares (`pub use
  acme_tls::inner` in `tls.rs`, called as `crate::tls::inner::provider()`,
  is `acme_tls::inner::provider`, and `pub use acme_tls as inner` the
  crate's root `provider`). A name the module's own scope
  imports by neither comes from its globs (`pub use acme_tls::*`, read
  through its aliases) when all of them leave the crate: the first to
  reach a workspace crate's function, as a named import does, else none
  (`pub use rustls::*`). One re-exported from elsewhere in the crate,
  by name or by a glob of the module's (an inline module
  counts as the crate's), falls back to
  the crate's only one of that name. Without the import, a
  `crate::tls::provider()` call reached an unrelated `provider` of the
  caller's crate and reported a false cycle. An inline module's
  re-export (`mod tls { pub use acme_tls::provider; }`) still falls
  back: the adapter keeps only each file's own scope's imports. Before, a name several modules
  define (`plan`, `resolve`, `new`) stayed unresolved, or went to the
  caller's own file's: on the 739k-line workspace, naming the module
  resolved 362 more calls and found 4 more real cycles. On a
  188k-line Rust service 206 of 6,736 resolved calls were of this kind,
  and on a 739k-line workspace 41. A type path in a call
  (`chrono::Utc::now()`) keeps to its crate, as a typed method call
  does.
- `self.m()` resolves to the caller's type. `x.m()` on a value whose type
  the code states resolves as `Type::m()` does: a parameter (`store: &mut
  Store`, `Self`), a typed `let` or one bound to a struct literal, a
  field chain from the impl, a typed variable or a call's result
  (`self.ctx.db.query()`, `req.store.get()`, `make().inner.run()`, each
  field's type read where its struct is declared, in its file and inline
  module, and of two types of one name in a crate the one in the module
  the path names, `b::foo::Db` crate `b`'s `foo`), or
  a value built by a call (`let s = Store::new()`, `Db::connect().await?`,
  a chained `Store::open()?.get()`, also through `map_err`, `context`,
  `unwrap` or `expect`, the last two unwrapping as `?` does, when the
  repository defines no method of that name for the value; an adapter
  or a `?` after a field unwraps the field (`make().inner.unwrap().run()`,
  `self.inner.unwrap().run()`, `self.ctx?.db.query()`, each field
  recording what unwrapping leaves of it): its own
  `unwrap` is a call like any other, with its own result). For the last, each function records
  its result types (`Unit.Results`): as returned, and what a `?` leaves,
  the type inside a `Result` or `Option`; an `async fn` returns a future,
  of no type here, and records apart what its `.await` and `.await?`
  give, so a future's own methods (`make().map(..)`) never reach its
  output's. The graph resolves the producing call first, unless
  it was only guessed, and reads the result's path where the producer is
  (`Self` and `crate::` are the producer's crate). The
  adapter strips references and looks through `Box`, `Arc` and `Rc`, gives
  a trait object (`dyn Store + Send`, `impl Store`) or a type parameter
  (`S: Store`, also in a `where` clause) its trait's path when one trait
  that is no marker (`Send`, `Clone`, `'static`) bounds it, and
  primitives, closures (`Fn(u8)`) and other type parameters no type. A
  call on a trait (its type marked as one, so a struct of the name is
  not taken for it) reaches the method of the trait's only non-test
  implementation in its crate or a crate importing from it, or the
  trait's default when that implementation leaves it out; with several,
  which one runs is not known, and the call resolves to nothing rather
  than to a method guessed by its name. A method neither the trait nor
  an implementation declares (a supertrait's) is guessed by its name, as
  supertraits are not followed. It
  drops a
  variable's type where a `let`, a pattern (`match`, `if let`, `for`) or a
  closure parameter shadows it, until its block ends, except that `Some(x)`
  or `Ok(x)` (in `if let`, `while let`, a let-else or a `match` arm) binds
  what a `?` leaves of the call it matches, or of a variable holding one
  (`if let Some(s) = find()`), unless an imported variant of another
  enum is named so; a `let` takes effect
  after its value, a `for` pattern in its body alone, and an `if let`'s
  or `while let`'s bindings from right after their value (so later
  operands of a let chain see them), not in an `else`. A field whose struct name two modules of a crate
  declare with different types, or one of them with none it can tell
  (`db: T`), is unknown. A type keeps its path,
  qualified by the `use` imports visible where it is written (its
  module's, not a parent module's, and, in a function's body, those of
  each enclosing block): `Client` imported from reqwest is
  `reqwest::Client`, and `m::Client` after `use crate::model as m` is
  `crate::model::Client`. A bare name is then the caller's crate's own
  type (a glob import, `use b::*`, is not followed). A path rooted in a
  workspace crate, in
  `crate`, `self` or `super`, or in one of the caller's crate's modules
  (`model::Client`, by the paths of all its files and the inline `mod x
  { .. }` blocks holding functions, each function recording the inline
  module it is in, `Unit.Module`) resolves in that crate alone;
  one rooted anywhere else is an outside crate's, and calls on it, as on
  a type with no methods in the repository (`Vec`, `Option`, serde's
  `Value`), resolve to nothing. An untyped `x.m()`, or one on a repository
  type without that method (a trait's default, perhaps), resolves only
  when one method of that name exists, and never for common
  standard-library method names (`as_ref`, `len`, `push`, `find`,
  `collect`, ...): on a large Rust codebase, resolving those by
  uniqueness put one identifier type's `as_ref` into 80 feature slices.
- Outside its own crate, a call resolves only into workspace crates the
  caller's crate imports from in its code, not in its tests: a crate used
  only as a dev-dependency is not a dependency.
- Crates are named as code names them, from `Cargo.toml` (`[lib] name`,
  else `[package] name`, dashes as underscores), not after their
  directory: `crates/auth` is `acme_auth`.
- Calls inside macros are not visible.

On a large Rust codebase these rules left 13 distinct cross-crate links
in feature slices, all into crates the services really use (its
credential, tracing and protocol-translation crates). Before them,
about half of 134 cross-crate links were wrong.

On a large Rust codebase, 84% of free calls to repository functions
resolve; most unresolved method and path calls are standard-library calls
whose names the repository also defines.

Typing method calls, measured on the 739k-line Rust workspace: most
method calls with a stated operand type are on types from outside the
repository (`Vec` 1,009, `Option` 849, serde's `Value`, maps,
`Formatter`), which no longer get guessed. Resolved calls went from
13,770 to 14,322 of 73,038. In its largest crate (138 modules) the
layers went from 15 to 12, the shared helpers gained methods reached
through fields, and three upward calls appeared, each a real cycle
between two modules that call each other: in two of them a low-level
module calls a method of a type a module above it defines, on a value
it holds. Whether the map shows the weaker direction of such a cycle
as a break depends on the weights of both, so one of them came and went
as review fixes changed which calls resolve. `check` reported the same
candidates. Typing values built by calls then resolved 14,524 calls
(14,322); the layers, breaks, helpers and `check` stayed the same.
Following field chains past the impl's own fields, each type read where
its struct is declared, resolved 129 more on the workspace (14,891 to
15,020) and 45 on the service, and showed two more real cycles, each
reached through a field of a typed variable. Typing values of a trait
and binding `Some(x)` and `Ok(x)` to what unwrapping a call leaves
resolved 109 more calls by type rather than by name alone there
(13,607 to 13,716) and 13 on the service (2,769 to 2,782); with calls
on traits of several implementations no longer guessed, all resolved
calls went from 15,057 to 15,085. `check` reported the same
candidates.

### Entry points

Entry points are found by small per-framework detectors that recognise route
registration:

- Go: `net/http`, chi, gin
- Rust: axum, actix-web
- TypeScript: express, NestJS, Next.js route handlers

Also supported: explicit entry points (`--entry pkg.Func`), and a generic
fallback (exported functions with no callers).

As built: TypeScript's are route handlers. A module-level call of an HTTP
method with a path and a handler (`router.get("/account/me", auth, async
(req, res) => {...})`, as Express, Hono and Fastify register routes) makes
the handler a unit named after its route (`GET /account/me`): before,
inline handlers belonged to no unit, so on a 590-file Express app 136
handlers, most of its route files' 15,800 lines, went unanalysed. A
Next.js route file's exported HTTP method (`export async function GET`)
is one too. They are marked `Unit.Entry`. On that app the handlers
added 59 candidates: near-miss families of handlers that each load a
record, answer 404 and check access, copied blocks, a parallel flow and 4
shared preambles (the same session check at the top of handlers across
files). Otherwise, entry points are methods implementing a trait declared in a
generated file, which covers OpenAPI-generated server traits (the index
keeps each file's declared traits, including generated files'). On
a large Rust codebase that finds 189 entry points, including the 81
operations of a development mock service. `ddslop flows` lists each entry
point and its slice (breadth first, `--depth`, default 6; test code is left
out), as text or JSON.

### Slice extraction

A slice is the call tree reachable from one entry point. To keep slices
meaningful:

- Stop at the standard library and third-party dependencies.
- Limit depth.
- Collapse ubiquitous utilities (logging, config access) into leaf nodes.

### Step labelling and alignment

Each step in a slice is labelled with a role such as decode, validate,
authorise, query, transform or respond, using heuristics on names,
signatures and the libraries called. Slices are then aligned (sequence
alignment over steps, tree edit distance over call trees). Steps are weighted
by distinctiveness, TF-IDF style, so steps every slice shares (logging, the
database client) do not make all slices look alike.

Aligned steps backed by fragment clones are strong evidence. A group of
slices sharing most steps produces an `extract-pipeline` candidate:
middleware, a generic handler or a shared service.

```mermaid
flowchart LR
    subgraph s1["POST /users"]
        direction TB
        u1[decode] --> u2[validate] --> u3[authorise] --> u4[insert user] --> u5[respond]
    end
    subgraph s2["POST /orders"]
        direction TB
        o1[decode] --> o2[validate] --> o3[authorise] --> o4[insert order] --> o5[respond]
    end
    u1 <-. aligned .-> o1
    u2 <-. aligned .-> o2
    u3 <-. aligned .-> o3
    u5 <-. aligned .-> o5
    s1 --> cand["extract-pipeline:<br/>generic create handler,<br/>insert step as parameter"]
    s2 --> cand
```

Labelling is fuzzy and is where an LLM excels. ddslop extracts and aligns
slices precisely and includes the raw steps in its output, so the consuming
agent can make the final semantic call.

As built, without role labels: two features are compared on their *own*
steps. Steps both reach are reuse, not duplication, and steps reached by
more than a quarter of all features (and more than two) are shared
infrastructure, so neither counts; steps under `--min-nodes` are ignored.
Similar step pairs come from MinHash LSH over the slice functions,
verified with structural similarity of at least 0.7. Each pair of
features matches its own steps greedily, most similar first. A pair with
at least 4 matched steps covering at least a fifth of its own code is
parallel, and parallel pairs are grouped into families with the same star
clustering as near misses. `check` reports each family as a
`parallel-flow` candidate: the entry points as occurrences, `steps` with
the function playing each role in every feature and its similarity to the
anchor's, and an `extract-pipeline` suggestion. Diff mode keeps a flow when
any step changed.

On a large Rust codebase this found 6 families, all real: 11
`Management` write operations sharing a handler -> authorise ->
fingerprint -> read receipt -> build event -> interpret -> refuse pipeline
(17 aligned steps), 7 history and finance listings, the three `OwnerApi`
operations (54% coverage), 4 control updates, and `settle_attempt` with
`submit_late_evidence` (9 steps). A single matched step is already a near
miss, which is why 4 steps are required; coverage stays low even for real
families because each feature also has steps of its own. Feature
comparison adds about 0.35 s to a warm check there.

### Uses of the call graph in the fragment layer

- Ranking: code reachable from many entry points is a higher-value fix.
- `inline-wrapper` targets: the function a wrapper forwards to.
- `delete-dead` suggestions: code unreachable from any entry point (built
  instead as a word count, which needs no resolution; see above).
- Choosing the canonical occurrence for `reuse-existing` (most callers).
- Placement: the deepest module shared by all callers.

## Map layer

Sections 1 and 2 are built (`internal/codemap`, `ddslop map` with text
and JSON output; see As built below), section 1 with the cycles its
layers collapse, and section 3 in part: the
flagged `parallel-flow` families, as measurement left the other two
rules nothing real to report yet. Section 4 is built for error checks
and error wrapping in Go and Rust and error values in Rust, and section
5 for drift from those idioms, and `--lang`; their other concerns and
sources and Markdown output are planned.

The fragment and flow layers find copies after they are written. Most of
them were written because the agent did not know how the codebase already
does the thing: which helper wraps errors or opens a transaction, which
layer a new endpoint goes through, what an existing endpoint of the same
kind looks like. `ddslop map` answers that before the agent writes: a
compact description of the codebase's conventions, derived from evidence
ddslop already has (the call graph, entry points, `parallel-flow` families
and detector results). Like pattern proposals, it is a fixed set of rules
with no model: the same code always gives the same map, and the agent
judges what applies to its change.

### The command

`ddslop map [path]` prints the map as text, JSON or Markdown. It reads
the index like `check` and never changes source files. Every section is
capped (`--limit`, default 10 entries) so the whole map fits in an
agent's context; on the 735k-line codebase the aim is under 300 lines of
text and under half a second on top of a warm index.

Each language gets a map of its own, as each is analysed on its own
elsewhere: a repository with a Rust service and a Go tool gets a Rust
map and a Go map (`--lang` picks one). The JSON output is a list of
maps, each labelled with its language, even when there is only one. Most of a map is specific to the
codebase rather than the language, since its layers, helpers and features
come from the code itself. What depends on the language comes from its
adapter: what a module is, what counts as an interface, and the idioms in
section 4.

### Sections

In the order they are built; each ships only once measured (below).

1. **Layers.** A module is a Go package or a Rust module directly under
   its crate. Resolved calls outside test code give a module graph,
   weighted by the number of calls. The layers come from the dominant
   direction of the calls, so the calls that break them cannot shape
   them: in each cycle (strongly connected component), an edge is set
   aside only when it is weak next to the other edges on a cycle through
   it (a small fraction of the weakest of them, so the test does not
   depend on the size of the component; the fraction comes from
   measurement), the lighter direction between two modules being the
   simplest case. A
   component that is still cyclic after that has no dominant direction:
   its modules are peers, collapsed into one node that shares a layer,
   rather than ordered by a tie-break the calls do not support. What
   remains is acyclic, and each module's layer is its
   longest-path depth from the graph's sources, the modules no other
   module calls. Entry-point modules are sources, but so are the tops of
   parts no entry point reaches (a background worker, a library-only
   subsystem), so every module gets a layer. The map
   lists the layers with their modules, then the calls that break them:
   - an upward call: a set-aside edge whose caller ends up in a lower
     layer than its callee (edges closer to balanced are never set
     aside: their modules are peers and share a layer instead; with
     overlapping cycles, a set-aside edge can end up going down, and is
     then an ordinary call, not a break);
   - a bypass: an edge that skips a layer, from a module whose calls to
     that target mostly go through a module in between ("3 functions in
     `handlers` call `store` directly; 40 calls go through `service`").
     Longest-path depth keeps `store` below `service` despite the direct
     edge, so the skipped layer stays visible. Only a module otherwise
     reached from the skipped layer alone can be bypassed: one that other
     layers call too (shared types, utilities) is a foundation everyone
     uses, not a layer to go through.
   Only resolved calls count, so the map states the share of calls that
   resolved, and a flat codebase with no layering gets no layers rather
   than invented ones.
2. **Shared helpers.** The functions called from the most other modules
   (callers counted per module, so one busy module does not dominate),
   leaving out entry points, test code and pass-through wrappers (already
   reported by `check`). Each entry gives the name, file and line, the
   first line of the signature, and the modules calling it. This is
   `ddslop similar` turned around: the agent sees what to reuse before
   drafting anything.
3. **Typical features.** Every `parallel-flow` family is a `check`
   candidate, so the map always shows one flagged: the member most
   similar to the others (the medoid of its step similarities) as the
   current shape, its steps with the shared helpers each calls, the other
   members, and extracting the pipeline as the way forward, never as an
   example to copy (see Concerns). The example to follow comes from
   features that already share their pipeline, which is what a family
   looks like once extracted: entry points of one trait or interface that
   call the same shared helper (section 2), such as a generic handler,
   give that helper and the entry point calling it as the example ("to
   add an operation, call `handle_write` as `create_order` does"). Other
   entry points are grouped by the trait or interface that made them
   entry points, with the member reaching the most shared helpers as the
   example. Such a group only gives an example: one generated interface can hold unrelated
   operations (health and sign-in routes next to authenticated ones), so
   its members are not peers for section 5.
4. **Idioms.** For each concern the language adapter knows, which form
   this codebase uses and how consistently: "errors: `fmt.Errorf` with
   `%w` in 92% of wrapped returns; 6 functions return `errors.New`
   strings". Each form is recognised by fixed syntax rules the adapter
   already has the evidence for (calls, `defer`, derives, match arms),
   so no types are needed. The concerns and forms, first set:

   | Concern | Rust forms | Go forms |
   | --- | --- | --- |
   | Error values | error enum (`thiserror`), `anyhow` | sentinel errors, custom error types |
   | Error wrapping | `?` with `From`, `map_err` to a helper | `fmt.Errorf` with `%w`, with `%v`, unwrapped |
   | Error checks | match on the variant, compare the message | `errors.Is` and `errors.As`, `==`, compare the message |
   | Scopes (transactions, leases) | closure helper, RAII guard (rolls back on drop, `commit` at the end), `commit` and `rollback` on each path | closure helper, `defer tx.Rollback()` with `Commit` at the end, `Commit` and `Rollback` on each path |
   | Authentication in handlers | extractor, middleware layer, inline check | middleware `func(http.Handler) http.Handler`, inline check |
   | Kinds and states | `enum` with `FromStr`, strings | typed constants with `iota` and `String()`, strings |
   | Parameter groups | struct | options struct, functional options |

   The forms within one concern are alternatives: a codebase uses one or
   another for the same job. A form is the whole pattern, so a deferred
   `Rollback` with a `Commit` on success is one form, counted once.
   Forms are compared only for the same resource: scopes are grouped by
   the call producing the value (as `setup-teardown` groups them), so a
   closure helper for transactions and a guard for leases are two
   conventions, not one with drift. Practices that work together (a
   sentinel error, wrapped with `%w`, checked with `errors.Is`) belong
   to separate concerns, so following all of them is never a deviation; a form that
   turns out to combine with another in measurement moves to its own
   concern. A form is the convention when most occurrences of the
   concern use it (the share comes from measurement). The codebase's convention wins
   even when it is not the textbook idiom, because consistency is what
   prevents the next copy, unless that form is itself repeated code (see
   Concerns). Where a concern has no convention (too few occurrences, no
   form in the majority, or a majority form that is duplicated), the map
   says so and names the idiomatic form: the pattern proposal's
   (`suggestion.pattern`) for a concern that has one, which gain Go forms
   (middleware for `extractor`, `defer` for `closure-helper`, typed
   constants for `enum`) and later TypeScript ones; otherwise, as for the
   error concerns, the form the adapter marks idiomatic in its table of
   forms. ddslop never guesses one.
5. **Deviations.** A `check` candidate, `convention-drift` with suggestion
   `follow-convention`, for code that breaks a convention most of its
   peers follow: the bypasses from section 1, entry points of one
   `parallel-flow` family (features already shown to work alike) that
   skip a shared helper (such as a sign-in extractor) that most of the
   family call, and code using another form for a concern than the
   idiom from section 4. The target is what the peers do instead, which
   always exists: for a bypass, the function in the middle module that
   the source module's other calls into the target go through most; for
   a skipped helper, the helper; for an idiom, the occurrence of the
   convention's form closest to the code (same module first). Only an
   occurrence in no other candidate of the same concern drifts (see
   Concerns). When the code
   belongs to a typical
   feature from section 3, that feature is named as the example. As
   a candidate kind it works with baselines and diff mode unchanged;
   SARIF needs the kind registered as a rule in `internal/report/sarif.go`
   (the `rules` list, which `ruleShort` is built from), with its test, like
   every new kind. With the pattern proposals it forms one model (see
   Concerns).

### Concerns: one model for map and check

The map and `check`'s pattern proposals look at the same code: an
opening sign-in check, a transaction scope, a match on strings. Built
apart they would give an agent opposite advice ("follow the convention"
and "replace it") and report the same lines twice. So they share one
model. A concern is a job the code does in many places; its evidence is
gathered once, by the detectors that exist; `map` describes it and
`check` reports candidates on it:

| Concern | Evidence | `map` shows | `check` reports |
| --- | --- | --- | --- |
| Feature pipelines | entry points, `parallel-flow` families, shared helpers entry points call | the shared pipeline a group of entry points calls, and every family flagged | `parallel-flow` |
| Opening checks (sign-in, permission) | `shared-preamble` copies; entry points calling one shared helper first; in Rust, an extractor type among a handler's parameters (`Unit.Params`). Middleware attached at route registration is not recognised yet | the helper or extractor most entry points use, or the copied check flagged | `shared-preamble`; `convention-drift` for an entry point skipping the helper or extractor |
| Scopes | `setup-teardown`'s scopes (`Unit.Scope`), per producing call | the closure helper or guard for each resource, or manual copies flagged | `setup-teardown`; `convention-drift` |
| Kinds and states | `string-kinds` matches, enums | the enum, or the strings flagged | `string-kinds`; `convention-drift` for strings matched where the enum exists |
| Parameter groups | `parameter-group` | the groups flagged; a struct that already holds a group is not recognised yet, so this concern has no conventional or drift state | `parameter-group` |
| Errors | per-adapter error forms (section 4) | the form of each error concern | `convention-drift` |
| Layers | the module graph | the layers, and the cycles they collapse | `dependency-cycle` for modules of a Rust crate depending on each other in a loop, by calls or paths, or TypeScript directories, by calls or imports; `convention-drift` for bypasses |
| Helpers | the call graph, clone groups | the shared helpers, a helper with copies flagged | the clone candidate |

Every occurrence of a concern is exactly one of:

- **conventional:** an occurrence of the convention's form, when the
  concern has a convention (a majority form that is not itself repeated
  code);
- **duplicated:** part of a clone, pattern proposal or `parallel-flow`
  candidate of this concern, whose suggestion is the fix;
- **drift:** another form where a convention exists, in no other
  candidate of this concern: a `convention-drift` candidate;
- **open:** the concern has no convention, for any reason (too few
  occurrences, no form in the majority, or a majority form that is
  duplicated), and the occurrence is in no candidate of this concern: the map
  lists the forms and names the idiomatic one, and `check` reports
  nothing, since there is nothing to drift from.

Three rules follow:

1. **One home.** Each concern's evidence comes from one detector: the
   map's idioms read `setup-teardown`'s scopes and `string-kinds`'
   matches rather than recognising them again. The idiomatic form for
   each language lives in the pattern proposal's `suggestion.pattern`
   where the concern has a proposal, else in the adapter's table of
   forms (the error concerns), and the map's fallback reads it from
   there.
2. **Duplication first.** Repeated code is never a convention to follow.
   When the majority form is duplicated (an inline sign-in check copied
   into 7 handlers), the map reports the concern without a convention,
   the current form flagged with its candidate, and the candidate's
   pattern as the way forward. A typical feature whose family is a
   `parallel-flow` candidate is shown the same way, never as "follow
   `create_order`".
3. **One candidate per occurrence and concern.** Pattern proposals come
   first, as the most specific (a block clone that is a preamble is
   already reported as `shared-preamble`, not twice), then clone kinds,
   then `convention-drift`. Only candidates of the same concern suppress
   one another: an entry point in a `parallel-flow` family that also
   skips the sign-in extractor keeps its `convention-drift`, since
   extracting the pipeline does not restore a check one member lacks.

Map entries and candidates carry the concern's name (`concern` in JSON),
so an agent reading "kinds: no convention, 7 string matches flagged" in
the map finds the `string-kinds` candidates in `check`, and one reading a
`convention-drift` candidate finds the convention it drifts from.

The JSON output for one language, shortened:

```json
{"maps": [{
  "lang": "rust",
  "calls": 52140,
  "resolved_calls": 43800,
  "layers": [
    {"depth": 0, "modules": ["api::handlers"]},
    {"depth": 1, "modules": ["orders::service"]},
    {"depth": 2, "modules": ["orders::store"]}
  ],
  "breaks": [
    {"kind": "bypass", "from": "api::handlers", "to": "orders::store",
     "via": "orders::service", "calls": 3, "usual_calls": 40,
     "functions": ["api/src/handlers.rs:212 refund_status"]}
  ],
  "helpers": [
    {"name": "with_tx", "file": "orders/src/store.rs", "line": 31,
     "signature": "pub async fn with_tx<T, F>(pool: &Pool, f: F) -> Result<T>",
     "modules": ["api::handlers", "billing::service", "orders::service"]}
  ],
  "features": [
    {"pipeline": "handle_write", "example": "create_order", "members": 6},
    {"flagged": "parallel-flow", "shape": "refund", "members": 11,
     "steps": ["authorise", "fingerprint", "read_receipt", "build_event"]}
  ],
  "idioms": [
    {"concern": "scopes", "convention": "closure-helper", "share": 0.9,
     "example": "orders/src/store.rs:31 with_tx", "others": 6},
    {"concern": "kinds", "convention": null, "flagged": "string-kinds",
     "pattern": "enum", "candidates": 3}
  ]
}]}
```

### How agents use it

The skill has a step before starting a feature: run `ddslop map --format
json .`, put new code in the layer its neighbours use, reuse the listed
helpers, treat breaks as hints, not errors (2 of the 4 measured were
arguable), and, for a feature of the same kind as a flagged family,
extract its pipeline rather than copy a member, and write each concern
in the codebase's form (the language's idiom where it has none). Like the
rest of ddslop, it runs when the agent decides to, never from a hook.
`--format md`, once built, will let a team commit the map as notes for
agents; ddslop never writes that file unasked.

`check` does not print the map. The two answer different questions at
different moments: `map` before writing (what are the conventions?),
`check` after (did this change break one, or copy something?). `check`
shares the map's analysis only to report `convention-drift` candidates,
so a full check, diff mode and CI enforce the conventions without anyone
reading the map:

```mermaid
sequenceDiagram
    actor Dev as Developer
    participant Agent as Coding agent
    participant D as ddslop

    Dev->>Agent: Implement feature
    Agent->>D: ddslop map
    D-->>Agent: Layers, helpers, typical features, idioms
    Agent->>Agent: Write code following them
    Agent->>D: ddslop check --diff main
    D-->>Agent: Copies and convention-drift candidates
    Agent->>Agent: Fix them
    Agent->>Dev: Open PR
```

### As built

`internal/codemap` computes sections 1 and 2 from the call graph `flows`
uses, and `ddslop map` prints them per language (`{"maps": [...]}`, each
map with `lang`, `scope`, `calls` and `resolved_calls` counts as in
`flows`, `layers`, `unplaced`, `breaks` and `helpers`), each list capped
by `--limit` (default 10; left-out modules are counted in `more` and
`unplaced_more`). `--lang go` or `--lang rust` prints that language's map
alone (an empty list when it has no code there), and `--crate` with
`--lang go` is refused, as a crate is Rust's.

The map has two levels for Rust. A workspace is described by crate
(`"scope": "crates"`): the layers the crates form, the breaks between
them, and a summary per crate (`crates`: its modules and the layers they
form). `--crate NAME` describes one crate's modules (`"scope": "crate"`),
from the calls inside it alone, and a repository with one crate gets that
view by default. Cargo forbids cycles between crates, so the crate view
only ever shows bypasses; the cycles measured were all between modules of
one crate. Go keeps one level (`"scope": "packages"`): a package is
already the unit, and Go codebases measured 4 to 6 layers. Helpers stay
counted by module in both Rust views, narrowed to one crate's modules
under `--crate`. Units are grouped by a `Grouping` (module, crate, or a
crate's modules), which names each file once.

- A Go module is the package directory; a Rust module is the crate's
  name (as `flows` reads it from `Cargo.toml`) with the module directly
  under `src/` (`acme_orders::store`), `lib.rs` and `main.rs` being the
  crate itself, and a crate at the repository root (`src/` at the top)
  unnamed (`store`), whatever its manifest says, so adding a root
  `build.rs` renames nothing. A library whose manifest moves its root
  file (`[lib] path = "lib/core.rs"`, read by `rust.LibPath`) keeps its
  modules beside that file instead: `lib/store/client.rs` is
  `acme_orders::store`, and `lib/core.rs` the crate itself. The same
  libraries (`flow.Libraries`) place its files in their crate for call
  resolution, which otherwise reads a crate from where `src/` is, so
  `crate::` calls between them resolve; without them such a library had
  no modules at all. Its files stop at its package: a nested package's,
  and the package's other Cargo targets (`src/main.rs`, `src/bin/`,
  `build.rs`, `examples/`, `tests/`, `benches/`, and all of `src/` when
  the library is outside it), are not the library's: they are a crate
  apart for call resolution and have no module of the library's crate.
  A library rooted under `tests/` or `benches/` (auto-discovery off) is
  parsed again as the production code it is, since the index reads a
  file there as test code by its place alone.
  Modules are those with functions: a module
  of only types or constants takes part in no call, so it has no place
  in the layers, and placing it on top as a source would be wrong.
- Only calls that name their callee count: `f()`, `Type::f()`,
  `module::f()` and calls on `self`. A call `x.m()` that the call graph
  resolved because one repository method is named `m` (marked in
  `Graph.ByName`) is left out: on the 188k-line Rust service such guesses made
  `Option::or`, `bool::then`, a query builder's `.name()`, a middleware
  chain's `next.run()` and reqwest's `.build()` look like shared helpers.
  The price is real methods reached the same way, such as a hash's
  `to_hex`.
  A call on an operand whose type the code states counts (see Parsing
  and language adapters, and the Rust rules under Symbol index and call
  graph), so calls through struct fields and parameters shape the
  layers, in Go also through values built by a call.
- A module no counted call goes to or comes from is unplaced (listed
  apart): nothing says where it belongs, and as a source it would land
  on top. Types-only crates are most of them.
- An edge's weight is its distinct caller and callee function pairs.
- One threshold, `weak` = 0.2, serves both rules: an edge is set aside
  when it carries less than a fifth of the weakest edge on the strongest
  cycle back (the widest path, Dijkstra with min in place of +), and a
  direct call is a bypass when it carries less than a fifth of the
  caller's calls into the skipped module. The cycle test is local, so a
  balanced ring of any size keeps all its edges and becomes one layer.
- A helper is called from at least 2 modules other than its own, ranked
  by how many; entry points and pass-through wrappers are left out, and
  the signature is the first line of the function as written.

Measured on ddslop itself (120 Go files, 602 of 2485 calls resolved,
0.27 s): six layers that match the design (the root package, `cli`, the
feature packages, `syntax` and `report`, `clone`, then `unit`,
`similarity` and `group`), and ten helpers, all real reuse targets (the
`syntax` functions both language adapters share, `similarity`'s hashing,
`group.Collect`). The first bypass rule reported three breaks, two of
them calls into `unit` and `similarity`, which nearly every package uses;
requiring the skipped module to be the target's only way in from above
left one, `cli` calling `syntax.IsGenerated` past the adapters that wrap
`syntax`, which is arguable.

Then on the reference codebases, by module, before the crate view:

| Codebase | Layers | Unplaced | Breaks | Helpers |
| --- | --- | --- | --- | --- |
| A Rust workspace (739k lines) | 19 | 31 | 3: 2 real cycles, 1 arguable | 25 listed, all real |
| A Rust service (188k lines) | 9 | 18 | 0 | 25 listed, all real |
| A Go service (103 files) | 4 | 0 | 0 | 1, real |

The breaks judged real are two dependency cycles between modules (a
realtime module reaching into a hosting module's plan while the hosting
module calls it; a code generator calling a client generator that uses
the first generator's type); the arguable one is the composition root
constructing a batch value directly. Before calls
by method name were left out, 6 of the 25 helpers listed on
the Rust service were such guesses, and before the bypass target had
to be reached from the skipped layer alone, ddslop reported `rust`
calling `unit` past `syntax`.

The 19 layers came almost all from one crate (138 modules over 18
layers; every other crate had 5 or fewer), so the global module view
mixed the architecture between crates with one crate's insides. By
crate, the workspace has 5 layers of 17 crates (two services on top,
then the core services, the API, credential and trace crates, the
protocol-translation crates, and a protocol crate at the bottom) and 7
unplaced, all test fakes and tools that run as their own binaries; the
Rust service has its main crate over its contract and types crates.
Warm, `map` takes 0.94 s on the workspace, about as long as `flows`
(0.88 s), which loads the same index and builds the same call graph,
against 1.8 s for `check`; `--crate` for its largest crate takes 0.89 s. Naming a file's crate and
module once per grouping rather than once per function took the crate
view from 1.7 s to 0.94 s.

Cycles (`codemap.Cycles`, `cycles` in JSON) are the groups of modules
whose calls form a loop, every call counted, also the weak ones the
layers set aside as upward breaks: each module of a group reaches every
other. The layers collapse such a group into one layer without saying
so, and inside it the map says nothing about direction. For each group
the map lists the pairs that call each other directly, with the calls
each way and a call site each way, those with the fewest calls one way
first, or, when no pair does, a shortest loop through the group; a
workspace map counts each crate's modules in cycles (`cycle_modules`).
A call through a value of a trait type (`dyn Store`, `S: Store`, a
TypeScript interface of ours) is no
module dependency, for the layers or the cycles: the call graph follows
it to the trait's only implementation, but the caller depends on the
trait, and the implementation's module, which imports the trait, would
otherwise close a loop that the code does not have (`Graph.Dispatched`,
per call). A function that also calls the implementation directly
depends on it, and that call is the cycle's site. On a Rust workspace
this removed two cycles, both of that shape, and changed no other.
Only Rust modules within a crate, and TypeScript directories, can form
one: Go's compiler forbids import cycles between packages, and Cargo
cycles between crates. A TypeScript directory, the module `map`
describes, depends on another it calls or imports from by a relative
path or a tsconfig path alias. An import of types only is none, as it
uses no value of the module: `import type { A }`, which compiling
removes, or
`import { type A }`, which `verbatimModuleSyntax` keeps as an empty
import that still loads the module, so a cycle through it is missed.
Nor is a re-export (`export * from`, a barrel's) or a dynamic
`import()`, which loads later, as code breaking a cycle does.
Measured: 37 cycles on Excalidraw, 12 on Hono, 14 on tRPC; most are a
directory and one below it, where the upper one holds both the code
wiring the lower ones together and a module they import back (a
logger, the configuration), so moving that module down a level breaks
them all. Taking the files directly in `src/` as modules of their own,
as Rust's are, was measured and dropped: Excalidraw's cycles went from
37 to 54, between single files.

A pair of directories is a cycle only when their files loop: a
directory's dependency on another counts when it joins two files of
one loop of files (`codemap.Graph.Loops`, the strongly connected sets of the
file graph of the same calls and imports), each loop grouped by
directory on its own so that edges of different loops close nothing.
The rest were one finding read many times. Sibling directories
depending on each other with no loop of files were mostly a directory
mixing layers: NestJS module directories hold both a controller using
the shared guards and a service those guards use. And a directory with
the directories below it was reported once per directory below, though
one move fixes them all: on a 1,600-file TypeScript monorepo, one
directory's aggregator imported 37 component directories, which
imported back its shared `rules.ts`, `unions.ts` and `helpers.ts`,
16 candidates. Such a directory is now one candidate for the upper
directory, action `move-shared-down`, keyed by it alone so it keeps its
fingerprint as directories below come and go: its values pair each
directory below with every file of the upper one it reaches back, so
moving them all clears it, each occurrence that way back's first call,
else import, not marked `ddslop:ignore`. Sibling directories without
a loop of files are no candidate. Measured: on that monorepo, 42
candidates became 14 for upper directories and no cycle; on a
1,700-file one, 69 became 22 cycles of real loops (entities importing
each other, mostly) and 10 for upper directories.

The map does not say which side of a pair is wrong. A weighted greedy
feedback arc set (Eades, Lin and Smyth) was measured for that: it broke
a 43-module group with 10 of its links (23 of 395 calls) and a 26-module
one with 16 (37 of 430), short enough to act on, but it chose against
what the modules are for. It kept a configuration module's calls into a
store and cut the store's calls into the configuration, and it cut nine
modules' calls into a provider module rather than the provider's one
call back; counting each link once instead of each call was no better.
Which way a dependency should point takes knowing what each module is
for, which the agent or a person reading the pairs has.

Measured on a 739k-line Rust workspace: its largest crate has 47 of 144
modules in cycles, a group of 43 with 5 pairs calling each other
directly and one of 4 with 1; a second service crate 26 of 50, in one
group with 12 pairs; its code generator 6 of 19. A 188k-line service has 31
of its main crate's 62 modules in cycles. The largest crate's pairs
include its configuration module and its store calling each other, the
configuration building the store's endpoint, which is the kind of call
the map exists to point at. Go codebases have none.

`check` reports each cycle as a `dependency-cycle` candidate (action
`break-cycle`, concern `layers`): a pair calling each other, with its
two calls as occurrences, or a group with no such pair, with each step
of its shortest loop. Each occurrence is the call's line, so diff mode
reports a cycle when a change touched one of its calls: that may be the
change that closed the loop, or only an edit on a line of a loop already
there, which is not the edit to undo. CI fails on it; a cycle the code already
had goes into the baseline, which knows it by its fingerprint (the crate and the
modules) whichever calls close it later. Like the map, it does not say
which call is the wrong way. Generated files are left out, and a
`ddslop:ignore` on one of the calls marks a deliberate pair. Measured:
25 candidates on the 739k-line workspace and 10 on the 188k-line
service, among them the configuration and store pair.

A call graph sees only calls, and modules depend on each other through
more than calls: in a 726k-line Rust workspace, two modules read each
other's constants and called nothing, and a third added methods to a
type of a module that called it.
So `check` adds every path a module writes naming another module of its
crate (`rust.References`: `crate::`, `super::` and `self::` paths in
code, types, `use` declarations and macro arguments, a `pub(in ..)`
visibility excepted) as an edge beside the calls
(`codemap.ReferencedModule` resolves `super` and `self` from the file's
place in the crate and its inline module; a path naming an item of the
root module names the root; only the library target's files count,
since a binary, a build script or an example is a crate of its own,
whose `crate::` names its own modules). A site is a call where one makes the edge, else the first line
naming the module, under the item it is written in; test code counts only
with `--tests`, and a `ddslop:ignore` on the line leaves the cycle out.
A `pub use` re-export is no dependency: a crate root re-exporting its
children while they use its items is Rust's facade, not a cycle. Nor is
a path through it: a child naming `crate::Refusal`, which the root
imports from `refusal`, depends on `refusal`, not on the root, and one
naming a name the root imports from another crate depends on no module
of its own. Root imports are the use declarations directly in the root
file, not those of its inline modules, functions or blocks, nor those
marked `#[cfg(test)]`; an alias of the root's own item or of the crate
(`use crate as facade`) is the root's, one from an inline module is the
root's too (it is part of the root module), chains of re-exports are
followed to their source, and a name a glob re-export supplies
(`pub use refusal::*`) is the module's that defines it visibly in its
own scope (`TopExports`: its top-level items and modules with a
visibility, not `pub(self)`, not an inline module's), else the module a
visible top-level use of it there names (`pub use super::foo::X`, read
from that module; `TopReexports`), else what that module's own visible
globs supply, followed through every glob once. A generated module's
names count too: paths resolve through it though its code is not
analysed. Otherwise every
crate whose root both re-exports a type and calls the module using it
showed a cycle with its root, and a glob facade hid every cycle among
its modules behind one with its root.
The map's cycles stay those of calls, as its layers are. Measured on
that workspace: 139 candidates where calls alone gave 31, the constants
pair among them.

Section 3 is built for its flagged families only (`codemap.Features`,
`features` in JSON). Each `parallel-flow` family `check` reports, found
by the same options (`min-nodes` from `.ddslop.yaml` included) and,
under `--crate`, shown whole when any of its entry points is in the
crate (it is one candidate, and extracting it takes every copy), gives
its anchor as the
`shape`, its aligned steps with the shared helpers each calls by name,
the other members, the concern (`feature-pipelines`), the candidate kind
(`flagged`) and the pattern that extracts it (`generic-pipeline`, from
`report.PipelinePattern`). The anchor is the member with the most
verified pairs to the others, and the steps are already aligned to it,
so it serves as the medoid the design asks for without a second
similarity pass. `--limit` caps the families and, per family, the steps
and other members.

The other two rules of section 3 were measured first and wait:

- **A shared pipeline.** On the Rust workspace (193 entry points in
  24 traits) no trait group's entry points call one shared helper
  directly; the most common, one reading the request's origin, is called
  by 7 of the 20 entry points of one API. Within the slice depth, the
  helpers most members reach are an error conversion (17 of 40 entry
  points of another API) and the sign-in check, which belongs to the
  opening-checks concern of sections 4 and 5. Neither is a pipeline to
  follow.
- **An example per trait group.** The member reaching the most shared
  helpers was the largest feature of its group rather than a typical one
  (84 and 274 functions in their slices), and 2 of the 16 examples were
  members of a flagged family, which must never be shown as an example.

The Rust service and ddslop have no entry points from generated
traits, and the 37 of the Go service form no family, so only the
workspace has families: six, the six `parallel-flow` candidates of
`check`, with shapes whose steps read as the pipeline (authorise, check
admissibility, attempt, interpret the outcome, refuse). The workspace map grew to 125 lines
of text, and computing the families takes about 0.27 s warm (0.97 s to
1.24 s for the map).

Section 4 is built for two concerns in Go (`codemap.Idioms`, `idioms`
in JSON). The Go adapter records each function's error forms with their
lines (`Unit.Forms`), from syntax alone: a check is `errors.Is` or
`errors.As`, `==` or `!=` between an error value and anything but `nil`
(a sentinel), or a comparison of `err.Error()`, directly or inside
`strings.Contains` and its kin; wrapping is `fmt.Errorf` with `%w`, or
with `%v` or `%s` and an error among its arguments. An error value is
told by Go's naming habit: `err`, or a name ending in `err` or `Err`.
An error interface is never compared with a string, so a name that only
ends like one compared with a string literal (`stderr == ""`) is no
check; `err` itself so compared can only be a string-backed error type
(`type Err string`), and is one.
The map counts each concern's forms over the non-test functions in its
scope and calls the most used form the convention when it holds a
majority of at least 5 occurrences; otherwise it names the adapter's
idiomatic form (`golang.IdiomaticForms`: `errors.Is/As` and `%w`). Every
form is listed with its count and first occurrence, so an occurrence of
another form is visible before section 5 reports it.

Measured on the Go service and ddslop: errors are checked with `errors.Is`
or `errors.As` in all 27 and 7 checks and wrapped with `%w` in all 24
and 10 wraps; the `==` and message comparisons the adapter recognised
were all in tests (5 and 15), which the map leaves out. The threshold
of 5 is not yet tested by a codebase near it. Scopes and kinds wait: on
the Rust codebases their only form was the duplicated one, already a
`setup-teardown` or `string-kinds` candidate, so the map would add
nothing to `check`; and on the Rust workspace the 6 functions of
its one `setup-teardown` candidate turned out to open two different
values (`client.transaction()` and `bounded(...)`), grouped by the
`map_err` after them until the opener looked through it.

TypeScript's error forms come from syntax as well
(`typescript.IdiomaticForms`: `instanceof/code` and `cause`). An error is
checked by its class or a stable field, one form as Go's `errors.Is` and
`errors.As` are: `err instanceof NotFoundError`, `err.code === "ENOENT"`,
a `DOMException`'s `err.name === "AbortError"` (the platform's way to tell
those apart, often after `instanceof Error`); or by its message,
compared, searched (`err.message.includes`) or matched
(`/x/.test(err.message)`). A new error of a class named like one
(`new HttpError(...)`) wraps another as its ES2022 `{ cause }`, or spells
it into its message (`err.message`, `String(err)`, `err` in a template or
a `+`). An error is a `catch` clause's parameter, or `err`, `error` or a
name ending in `Error` or `Err`; a plain `e` is not, being as often an
event, whose `e.code` is a key's. Measured on a Next.js monorepo, errors
are checked by class or field in 80 of 81 checks, the other a message
compared, and on a 590-file Express app in all 53; both mostly wrap into
the message (7 of 8, and all 8), which the map reports as their
convention beside the idiomatic `{ cause }`. Telling `code` and `name`
apart from `instanceof` reported five `DOMException` name checks as
drift, all correct code, so they are one form.

Rust's error forms come from syntax too. A check is a pattern
`Err(Path::Variant ..)` whose last segment is upper case (in a `match`
arm, `if let`, or `matches!`, whose arguments the parser leaves as
tokens, so its pattern is read from the text), or
a comparison of an error's `to_string()` (`==`, `contains`,
`starts_with`, `ends_with`) on a value named `e`, `err` or `error`, or
ending in `_err` or `_error`. Wrapping is `map_err`, or anyhow's
`context` given a message (a string or `format!`) or `with_context`
given a closure; other APIs share the names with a value argument
(OpenTelemetry's `with_context(cx)`). `?` with a `From` conversion looks like
any other `?` without types, so it is no form yet. The idiomatic check
is the variant (`rust.IdiomaticForms`); wrapping has no idiomatic form,
as `map_err` to a typed error and anyhow's `context` are both idiomatic,
one for libraries and one for applications, so a Rust map without a
wrapping convention names none.

Measured: the Rust workspace checks errors by variant in 476 of 477
checks, and the one message check (a tool matching a YAML parser's
error message) is real drift; it wraps with `map_err` in
all 2190 wraps. Before `matches!` and qualified paths were read, 43 of
those variant checks were missed, and before `context` needed anyhow's
arguments, 3 OpenTelemetry calls counted as wraps in a codebase that
does not use anyhow. The Rust service checks by variant in all 95, and wraps
with `map_err` in 183 of 265. The rest is anyhow's `context`, and not
only in binaries: the main crate depends on both anyhow and thiserror
and uses `context` across its modules (74 of 249 wraps there), while
its emulator crate mostly uses `context`. That mix is real, and the map
reports it as such: a 70% convention with the other form listed beside
it, and each crate's own convention under `--crate`.

Error values, how a function makes a new error, are built for Rust
(`error-values`): `Err(..)` holding a variant (`Fault::Busy`,
`Fault::Write(e)`, `Fault::Long { .. }`) is `variant`; one holding a
string (`format!`, a literal, `.to_string()`, `.into()` or `.to_owned()`
on one, `String::from`) is `string`; anyhow's `bail!` and `anyhow!` are
`anyhow`. An error passed on (`Err(e)`) or made by a constructor
(`Fault::new(..)`) is no form, nor is an error made inside another
macro, whose arguments the parser leaves as tokens. Binaries
(`src/main.rs` and files under `src/bin/`) record no error values: their
errors are printed, not matched by callers. The adapter knows a binary
by its path alone, so a module that only `main.rs` declares (`mod cli;`
in `src/cli.rs`) or a `[[bin]]` at another path counts as library code;
none of the measured codebases has one with string errors. Like wrapping, the concern
has no idiomatic form, as variants and anyhow are both idiomatic, so a
map without a convention names none.

Measured on six Rust codebases: the workspace makes errors from
variants in 1586 of 1704 (93%), and the Rust service with anyhow in
278 of 414, the rest variants; of four smaller codebases, two lean to
variants (59% and 51%), one to strings, and one has no
majority. Before binaries were left out, the workspace's command-line tools added
48 string errors, mostly usage messages, which made 29 of its 90 drift
candidates. Go waits: its forms (a sentinel such as `io.EOF`, a custom
error type, or an ad hoc `errors.New` or `fmt.Errorf`) work together
rather than as alternatives, sentinels for the errors callers check and
ad hoc errors for the rest, so a convention among them would make every
sentinel drift.

Section 5 is built for the error idioms (`codemap.Drifts`, kind
`convention-drift`, action `follow-convention`). `check` finds, per
language (Go's and Rust's forms are never compared), every occurrence of
another form in a concern whose convention holds at least 90% of at
least 5 occurrences across the repository's production code. With
`--tests`, test code has conventions of its own, measured and judged
apart: a test asserts an error's message and fails with a string where
production code would not, so held to production's conventions every
such test would drift, and counted with production code a suite free to
check errors by message once took a convention below 90% and every
drift of its concern, production code's included, with it. Measured on
a Rust workspace, its tests' error checks and wrapping hold their
conventions at 100%, and their error values are a mix (76% variants),
so a test drifts only from what the other tests do. The map names a convention
at a simple majority, which describes the code; drift needs more,
because below it the forms are a mix the code chose, not a slip:
the Rust service wraps errors with `map_err` in 69% and anyhow's
`context` in the rest, throughout its main crate. The candidate gives
the drifting form in `values`, the concern in `concern`, the share of
the concern's occurrences the convention holds in `share` (how close it
is to lapsing; the text line says "convention at N%"), the
convention's form as the suggestion's `pattern`, and as `target` the
convention's closest occurrence: in the same file the nearest, else the
first in the same module, else the first anywhere. Drift reads the code
`check` analyses: no generated files, and test code only with
`--tests`. The occurrences of one form in one function are one
candidate with an occurrence per line, so diff mode and SARIF see those
lines and not the code between them. A `ddslop:ignore` on a form's line
leaves that form out of the convention and the drifts, and the rest of
the function in. Its fingerprint holds the concern,
the form and the function, not the line, and a baseline matches a drift
only by that fingerprint, in both directions: matching on
`file#function`, as other kinds are matched, would let another kind's
entry, or a drift of another form in the same function, hide a new
drift, and a drift's entry hide a new candidate of another kind. No other candidate covers an
error concern, so rule 3 of the concerns model (one candidate per
occurrence and concern) has nothing to suppress yet. With
`--baseline-ref`, the change is judged by the conventions of the code
it started from, measured in the ref's checkout as its candidates are:
a share crossing 90% would otherwise make a drift of every old
occurrence of the other form, all new to a baseline that had no
convention, and fail a change that touched none of them, while one
falling below would hide the change's own drifts. A change may leave no
occurrence of the ref's conventional form at all, rewriting every one;
its drifts are reported with no `target`. A concern the ref has no
occurrence of is judged by the change's own convention; a baseline
file records no conventions.

Measured on the four codebases: one candidate, on the Rust workspace,
where a tool checks a `serde_yaml` error by searching its
`to_string()` for a phrase. That is drift from a
99.8% convention, but not a slip: the library's error has no variant
for it, so the message is the only thing to match. Without types ddslop
cannot tell an outside library's error from the codebase's own, so such
a place is left to a `ddslop:ignore` comment saying why, which the
rule's description and the skill ask for.

Error values drift on the Rust workspace alone (the other five have
no convention at 90%): 61 functions making string errors in a workspace
that makes them from variants elsewhere, such as a protocol translation
returning its error kinds as string literals and a constructor
returning the name of the argument it refused, which is the stringly
typed error the convention exists to avoid. Bypasses, skipped helpers in
`parallel-flow` families and drift from the scope and kind idioms are
the design's other sources and wait for their sections.

### Measurement before shipping

Each section is measured like the detectors: on the 735k-line and
188k-line Rust codebases and the 100-file Go service, read every reported
layer break, the top helpers, typical features and idioms, and keep a rule only
when what it reports is real. Thresholds (what "most calls" means for a
bypass, how many peers make a convention) come from that measurement,
not from guesses. Sections 1 and 2 come first; section 5 waits for 1 to
4, since a wrong convention would make every deviation from it a wrong
candidate.

### Not planned

- Architecture rules a user writes (in the style of ArchUnit or
  depguard): the map infers conventions from the code and has no
  configuration of its own.
- Prose written by a model: the map is data, and the agent explains it.
- Conventions across languages, as for the other layers.

Open question: whether name-based resolution resolves enough method
calls for the layers to hold without SCIP; Go's are typed from the
syntax where its types are stated.

## Modes

- **Full scan:** analyse the whole repository.
- **Diff mode (`--diff <ref>`):** report only candidates touching lines
  changed since `<ref>`, compared against the whole repository. This is the
  main agent workflow: the agent writes code, ddslop reports what it just
  reinvented, the agent fixes it before opening a PR. The agent runs it
  through the ddslop skill; it also suits a CI step on pull requests
  (`--diff origin/<base>`).

  As built: changed lines come from `git diff --unified=0 --relative <ref>`
  (committed, staged and unstaged changes), and untracked files count as
  changed in full. A deletion marks the lines on both sides of it, since
  removing code can make two functions identical. The analysis itself still
  covers the whole repository (about 1 second with an index), and the
  report keeps the candidates with an occurrence overlapping a change,
  marks those occurrences `"changed": true`, renumbers the candidates and
  records the ref as `summary.diff`. Restricting the comparison itself to
  changed-versus-all is left until the full analysis gets too slow. A bad
  ref, or a path outside Git, is an error rather than an empty report. On
  a large Rust codebase, `--diff HEAD~20` reported 5 candidates, such as
  two recently edited near copies of one operation's attempt step.

```mermaid
sequenceDiagram
    actor Dev as Developer
    participant Agent as Coding agent
    participant Repo as Repository
    participant D as ddslop

    Dev->>Agent: Implement feature
    Agent->>Repo: Write code
    Agent->>D: ddslop --diff main
    D->>Repo: Read changed units + whole repo
    D-->>Agent: Candidates (JSON)
    alt duplication found
        Agent->>Repo: Reuse existing code / extract shared code
        Agent->>D: ddslop --diff main
        D-->>Agent: No candidates
    end
    Agent->>Dev: Open PR
```

## Output

Four supported formats, chosen with `--format`:

| Format | For | Notes |
| --- | --- | --- |
| `text` | humans in a terminal | default when stdout is a terminal; `file:line` per occurrence, like a linter |
| `json` | coding agents, scripts | default when stdout is not a terminal; full candidate detail |
| `compact` | scanning a ranked list | one line per candidate with ID, kind, score, copy count and files |
| `sarif` | GitHub code scanning and other CI viewers | SARIF 2.1.0; candidates show as annotations on the PR diff |

Path filtering selects candidates with an occurrence in the given file
or directory, including occurrences in pipeline steps. It composes with
baseline and diff filtering and keeps the complete candidate. `--top`
limits the ranked output after filtering. The summary's candidate count
and the exit status use the full filtered list, and repository health
uses the whole analysis.

The file counts describe index work and analysis separately.
`parsed_files + unchanged_files` equals `files + generated_files` because
the index tracks generated files even though analysis skips them.

Every JSON candidate is self-contained:

```json
{
  "id": "c1",
  "fingerprint": "rust:9f2c41e07a3b5d10",
  "language": "rust",
  "kind": "renamed-clone",
  "occurrences": [
    {"file": "src/orders.rs", "name": "load_order", "start_line": 1, "end_line": 9},
    {"file": "src/users.rs", "name": "load_user", "start_line": 1, "end_line": 9}
  ],
  "differences": [
    {"kind": "identifier", "values": ["load_order", "load_user"], "lines": [[1], [1]], "local": true},
    {"kind": "identifier", "values": ["order_id", "user_id"], "lines": [[1, 2, 6], [1, 2, 6]], "local": true},
    {"kind": "literal", "values": ["\"... orders ...\"", "\"... users ...\""], "lines": [[2], [2]], "local": false}
  ],
  "suggestion": {"action": "extract-common", "parameters": 1},
  "score": {"nodes": 120, "lines": 9, "occurrences": 2, "duplicated_nodes": 120}
}
```

- `kind` is `exact-clone` (no differences), `renamed-clone` (same
  structure, different names or values), `near-miss` (statements added,
  removed or changed), `block-clone` (a run of statements repeated inside
  larger functions; occurrence lines are the run's lines, and the
  suggestion is always `extract-common`), `parallel-flow`,
  `duplicate-type`, `duplicate-constant`, `inlined-constant` (the
  constant, then each inline use), `dead-code`, `too-public`,
  `pass-through` or
  `single-impl-trait` (the trait, then its impl block). See the
  additional and simplification detectors above.
- `target`, when present, is existing code to use instead: the constant
  an `inlined-constant` repeats, or the function a `pass-through` wrapper
  calls.
- `similarity` is 1 for exact and renamed copies. A near-miss family lists
  its anchor first; each occurrence has its own `similarity` to the anchor
  and `unmatched_lines`: for a member, code the anchor lacks; for the
  anchor, code missing from at least one member. The candidate's
  `similarity` is the lowest in the family. Differences cover the anchor
  positions aligned in every member.
- Each difference is one tuple of values, one per occurrence, with the lines
  where it occurs in each copy. `local` differences are names every copy
  declares itself (its own name, parameters, local bindings): renames that
  need no parameter. Every other difference is a likely parameter.
- `suggestion.action` is `reuse-existing` when no parameters are needed and
  `extract-common` otherwise; always `extract-common` for near misses, whose
  unmatched code has to become optional.
- The report also has a `summary` with `files`, `generated_files`, `units`,
  `test_units`, `candidates`, the ddslop `version` and `health`: the
  analysed lines (of the functions, structs and constants compared), the
  duplicated lines (every copy but one per duplication candidate, each
  line once, without lines only a near-miss member has) and their
  percentage, and counts of unused functions and constants
  (`unused_functions`, named before constants counted), wrappers, single-
  implementation traits and parallel flows. Health always describes the
  whole analysed code, also in diff mode and with a baseline, so it can be
  tracked over time; it is comparable between runs of one ddslop version,
  since detection rules change. It is deliberately not a weighted grade:
  a blend hides what changed, and an agent told to raise a score might
  merge copies meant to diverge. On a 735k-line codebase it was 7.6%, on
  a 188k-line one 3.9% (SonarQube's default gate fails new code above 3%).
  Every analysis records its health in a `health` table of the index,
  with the time, the ddslop version and the Git revision (short commit,
  `-dirty` with uncommitted changes); an entry equal to the latest in
  all three adds nothing, so repeated runs do not flood it. The table is
  separate from the indexed files, so re-indexing after an upgrade keeps
  the history. `ddslop stats` shows the latest ten entries and the change
  in duplication over those made by the current version, noting earlier
  versions' entries as not comparable. Like the index, the history is
  local to a checkout.

Planned addition: typed parameter lists.

Flow candidates additionally list each slice's entry point and aligned steps.
Candidates are ordered by score. The `fingerprint` is stable across runs and
unaffected by line shifts, so baselines and suppressions keep matching after
unrelated edits.

## CLI and CI usage

ddslop ships as **one self-contained binary** and behaves like a linter: run
it locally or in CI, it prints findings, and the exit code says whether
anything needs refactoring.

### Commands

```text
ddslop check [path]          analyse and report (default command)
ddslop index [path]          build or refresh .ddslop/index.db
ddslop init [path]           set ddslop up for coding agents
ddslop stats [path]          describe the index without updating it
ddslop status [path]         show what ddslop has installed in a project, and what is out of date
ddslop uninstall [path]      remove the agent integration (--purge: the index too)
ddslop version               print the version
ddslop baseline [path]       record current duplication in .ddslop-baseline.json
ddslop similar FILE:LINE     list existing functions like the one at that line
ddslop explain ID            show one candidate in full, with its code
ddslop upgrade               replace ddslop with the latest release
ddslop map [path]            describe the layers and shared helpers
```

`ddslop similar FILE:LINE` answers the question an agent should ask
before keeping a new helper: what already exists like it? It compares the
function at that line with every other function using the near-miss
measure (bounded Myers over structure sequences, names and values blanked
out), so a renamed copy scores 1, and lists those at or above
`--min-similarity` (0.7, looser than check's 0.8 since this is a
search), most similar first. A brute-force scan with the length bound
takes under a second warm on a 735k-line codebase, so no MinHash index
is needed for one query.

`ddslop explain ID` shows one candidate in full: its summary, target,
values and differences, and each occurrence's code with line numbers,
lines holding a difference that becomes a parameter marked `*` and
near-miss lines only some copies have marked `+` (the first three
occurrences, or all with `--all`). ID is a candidate's id or its
fingerprint; ids number the candidates of one check, so explain takes the
same `--diff`, `--baseline` and size flags and filters the same way
(shared with check in one function).

The project commands follow pruner's CLI. `init` installs, per agent, a
skill and a `## ddslop` section in the agent's instructions file:

| Agent | Skill | Instructions |
| --- | --- | --- |
| Claude Code (default) | `.claude/skills/ddslop/SKILL.md` (with `allowed-tools`) | `CLAUDE.md` |
| Codex (`--codex`) | `.codex/skills/ddslop/SKILL.md` | `AGENTS.md` |
| Copilot (`--copilot`) | `.copilot/skills/ddslop/SKILL.md` | `.github/copilot-instructions.md` |

It also adds `.ddslop/` to `.gitignore` and builds the index. Re-running
it changes nothing; the section is replaced in place between its heading
and the next one, but only while it is one ddslop wrote: the current
template or a former one (`templates/former`). A section edited by hand
is the project's own rules, so it is kept, the skill is still updated,
and the report says the section was kept and that deleting it and
running `init` again gives ddslop's (`uninstall` keeps such a section
the same way, and says so); an instructions file shared through a symlink,
in either direction (`CLAUDE.md` -> `AGENTS.md`, or the reverse), gets one
section, written through the link into the real file, and the change
report names that real file. The skill tells agents when
to run ddslop, how to act on each candidate kind, and to skip copies that
are meant to diverge. Pruner's global installs are left out.

Agents use ddslop only through the skill, never through hooks: the agent
decides when to run it, and nothing forces it to stop or continue. This is
a deliberate decision, not a missing feature.

Main flags of `check`:

| Flag | Default | Meaning |
| --- | --- | --- |
| `--diff <ref>` | off | only report candidates involving code changed since `<ref>` |
| `--top N` | 0 (all) | show up to N candidates after filtering |
| `--path PATH` | off | only report candidates touching a file or directory under the analysis root (a missing path exits with code 2) |
| `--format` | `text` / `json` | `text`, `json`, `compact`, `sarif` |
| `--min-similarity` | `0.8` | drop near misses below this similarity |
| `--min-block-nodes` | `100` | drop copied blocks smaller than this (never below `--min-nodes`) |
| `--min-near-nodes` | `150` | drop near misses of functions smaller than this (never below `--min-nodes`) |
| `--min-nodes` | `50` | drop fragments with fewer syntax nodes than this (about 6–8 lines; to be tuned) |
| `--tests` | off | include test code, which is skipped by default |
| `--examples` | off | report findings in Rust example programs |
| `--fail-over` | off | exit 1 only when the duplication percentage (see health) is above this, instead of on any candidate |
| `--fail-on` | `0` | exit 1 if any candidate scores above this; `never` to only report |
| `--baseline` | off | ignore findings already recorded in this file (`ddslop baseline` writes `.ddslop-baseline.json`) |
| `--scip` | none | SCIP index for precise flows |
| `--lang` | all | restrict to `go`, `ts`, `rust` |
| `DDSLOP_INDEX_THREADS` (environment) | half the cores | files parsed in parallel |

Rust examples include files under the scan root's or a Cargo package's
or workspace's `examples/` directory, including nested packages, and
explicit `[[example]]` paths. Their module dependencies are excluded too,
unless also reached from production. They stay indexed for uses, call
resolution and trait implementations. By default, example-only code
does not contribute clone or declaration occurrences, and findings from
shared analysis that refer to examples are excluded before calculating
health metrics. Manifest-declared binaries and build scripts under
`examples/` remain eligible, as do modules reached by production code,
including through a build script or an inline Rust module's `#[path]`
declaration. Module discovery follows platform-dependent declarations
even when their references are optional. Test-only declarations and
test and benchmark files cannot bring an example module back into scope
unless `--tests` is set. Filtering example entry points
before grouping parallel flows preserves flows between production entries.
`--examples` opts in independently of `--tests`.

### Exit codes

| Code | Meaning |
| --- | --- |
| 0 | no candidates above `--fail-on` (after baseline and suppressions) |
| 1 | candidates found |
| 2 | usage or runtime error |

### Configuration

`.ddslop.yaml` at the analysed root holds the analysis flags' settings
and exclude globs:

```yaml
min-similarity: 0.75
min-nodes: 60
min-block-nodes: 120
min-near-nodes: 200
tests: false
exclude:
  - "**/*_gen.go"
  - "crates/fake-*/**"
```

A flag given on the command line overrides the file. Unknown keys are
errors, so a misspelt setting is not silently ignored. Excludes are
matched against paths relative to the root with `/` separators (`*`
within a segment, `**` across segments, matched by a small matcher of
ddslop's own rather than another dependency), when files are listed for
the index, so an excluded file also leaves the index. The file is read
with `gopkg.in/yaml.v3` (MIT and Apache-2.0).

Planned when a codebase needs them: generated-code markers, test-file
rules (analysing tests separately with their own thresholds), extra entry
points for feature flows, and a `--config` flag for a file elsewhere.

### Adopting on an existing codebase

A linter on a sloppy codebase must not fail every build on day one:

- **Baseline.** `ddslop baseline` records current findings, and
  `check --baseline FILE` reports only new duplication while the baseline is
  paid down. As built, each entry stores the candidate's occurrences as
  `file#function`, without line numbers, sorted for clean diffs. A
  candidate is known when all its occurrences appear together in one
  entry. Matching on occurrences rather than fingerprints keeps a near-miss
  family known while it shrinks during cleanup (its anchor and fingerprint
  change), and reports a new copy of known duplication. A candidate no
  entry knows that way is matched by function names, so duplication moved
  to another file stays known: of the entry's kind, with no more copies of
  a name than the entry recorded, with an occurrence still in place or the
  entry's fingerprint (shared names alone are no evidence; for the kinds whose fingerprint
  hashes their files, a flow's entry points or a single function or trait,
  and for a near-miss family, whose anchor a move can change,
  exactly the entry's functions: such a finding carries no identity of its
  code, so a finding that leaves one file while a finding of the same
  function arrives in another reads as moved, which is what a move looks
  like; the cost is one hidden finding in that coincidence, against a gate
  failing every real move of one), counted per file and function as
  the entry keeps them, each entry at most once, matched as a whole (a
  maximum matching that also places a candidate several entries know in
  place, the same code first), so a second family of the same
  functions or a further copy is still new. Measured on a Rust
  workspace across a day of refactors that moved code between modules:
  matching on files alone reported 10 known candidates as new, and names
  brought that to the one real new copy. Renaming a function still makes
  its duplication look new. A parallel flow is a suggestion over entry
  points, and a change that makes existing ones more alike regroups them
  into other flows: a flow is known when its entry points were all entry
  points of known flows or, with `--baseline-ref`, all functions the ref
  had (the ref's index lists them; a baseline file does not keep them). On
  the Rust workspace, a deduplication of API handlers regrouped two flows
  that a member-list fingerprint read as new. `check --baseline-ref REF` builds the baseline
  from the code at REF instead of a file, analysed with the same options
  in a temporary Git worktree (so its files are listed as a checkout's
  are) that is removed afterwards, with the current tree's configuration
  (replacing the ref's file, never writing through it; a path that was a
  file or a symlink at the ref has an empty baseline)
  file, so exclusions a change narrows bring no old duplication in as new:
  a pull request gate on what it adds,
  with no baseline to commit or keep current. The summary counts suppressed candidates
  as `baselined`.
- **Diff mode.** `--diff origin/main` in PR pipelines reports only
  duplication the PR introduces, compared against the whole repository.
- **Suppressions.** `// ddslop:ignore <reason>` on a line of its own
  applies to the first line below it that is neither a comment nor an
  attribute; after code, to its own line. A function, method, struct,
  enum or constant starting on such a line is left out of the analysis,
  and so is an error form on it and a string literal on it (a value that only happens to equal a
  constant, which `inlined-constant` would otherwise report). Leaving the
  code out, rather than dropping occurrences from finished candidates,
  keeps differences, scores and health consistent. Parallel flows still
  follow calls through a marked function. Markers come from the syntax
  tree's comments, so one inside a string is no marker, and a file is
  searched only when its text holds `ddslop:ignore`. A reason is
  required, so suppressions stay reviewable: a marker without one fails
  the run with its file and line. The summary counts marked declarations
  as `ignored`. Marking a block inside a function is not built.

### File discovery

Inside a Git repository, ddslop lists files with `git ls-files` (tracked and
untracked-but-not-ignored), so `.gitignore` is respected without a parser.
Outside Git it walks the directory and applies only the configured excludes.
Vendored and generated code is skipped by default.

### Index

Parsing is the expensive step, so extracted units are kept in a SQLite
database at `<path>/.ddslop/index.db` and only new or changed files are
parsed again. The design follows pruner's incremental indexer, which has
been used in practice:

- Two tables: `files` (path, mtime, size, generated flag, and the file's
  units as one gob-encoded blob) and `metadata` (key/value). Grouping happens
  in memory, so units are not split into their own table.
- A file is unchanged when its mtime (nanoseconds) and size both match the
  stored ones. pruner compares whole-second mtimes; nanoseconds plus size
  also catch an edit in the same second as the last run.
- Each run classifies files as new, modified, unchanged or deleted, parses
  the new and modified ones, and writes all changes in one transaction (WAL
  journal, `synchronous=NORMAL`). If any file cannot be read or parsed,
  nothing is written and the previous index stays.
- Changed files are parsed in parallel on half the CPU cores, at least one,
  so a run started by an editor or an agent leaves CPU headroom.
  `DDSLOP_INDEX_THREADS` overrides the count.
- `metadata.version` holds the SHA-256 of the ddslop binary. A different
  binary clears the index, because a new extractor may produce different
  units. This is the one addition to pruner's design.

Repositories should add `.ddslop/` to `.gitignore`. On a 735k-line Rust
codebase (915 files, 12 cores): about 4.7 seconds without an index, 0.4
seconds with one, 0.4 seconds after changing one file.

### CI example

```yaml
# GitHub Actions
- uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
  with:
    fetch-depth: 0                      # needed for --diff
- run: curl -sSfL https://raw.githubusercontent.com/heikki-laitala/ddslop/main/install.sh | bash -s -- --no-interactive
- run: >
    ~/.local/bin/ddslop check --format sarif --baseline .ddslop-baseline.json
    --diff origin/main . > ddslop.sarif
- uses: github/codeql-action/upload-sarif@33d7b85da1a04171e211befe2c739303b9a4c066 # v4.39.3
  if: always()
  with:
    sarif_file: ddslop.sarif
```

SARIF as built: SARIF 2.1.0 with one rule per candidate kind and one
warning per candidate. The primary location is the changed copy in diff
mode (so the annotation lands on the pull request's code) and the first
copy otherwise; the other copies are related locations, and the
fingerprint is a partial fingerprint so code scanning tracks a finding
across commits. Output for a large Rust codebase validates against the
official schema.

For agents, the skill runs the same command with `--format json` (for
example `ddslop check --diff HEAD --format json --top 10`), feeding candidates
straight back into the coding loop.

## Dependencies

Selection criteria, driven by the single-binary linter goal:

- **Single binary.** No runtime dependencies, no interpreter, no network.
- **Few dependencies.** Each one is a supply-chain and maintenance cost.
- **Own the core.** Algorithms that define ddslop's quality (similarity,
  anti-unification, scoring) are written and tested here, not borrowed.

- **MIT-compatible licences.** ddslop is MIT licensed; every dependency
  compiled into the binary must be MIT, BSD or Apache-2.0.

### Selected

| Purpose | Choice | Licence | Why |
| --- | --- | --- | --- |
| Parsing runtime | `github.com/tree-sitter/go-tree-sitter` | MIT | Official bindings, tracks upstream tree-sitter, maintained grammars. Uses cgo (see Build and distribution). |
| Grammars | `github.com/tree-sitter/tree-sitter-go`, `tree-sitter-typescript` (TS + TSX), `tree-sitter-rust`, each via `bindings/go` | MIT | Official grammars, compiled into the binary. |
| Go call graph | `golang.org/x/tools` (`go/packages`, `go/callgraph/vta`) | BSD-3-Clause | Precise Go call graph in-process; maintained by the Go team. |
| SCIP reading | SCIP Go bindings (`scip-code/scip`, formerly `sourcegraph/scip`) | Apache-2.0 | Only to read optional `--scip` indexes. Verify the canonical import path when adding. |
| Index | `github.com/mattn/go-sqlite3` | MIT | SQLite for the index of extracted units. Needs cgo, which tree-sitter already requires. |
| Hashing | standard library `hash/fnv` | BSD-3-Clause (Go) | Stable 64-bit hash for shapes and fingerprints. Switch to `github.com/cespare/xxhash/v2` (MIT) only if profiling shows hashing matters. |
| Concurrency | `golang.org/x/sync/errgroup` | BSD-3-Clause | Bounded parallel parsing and analysis. |
| Config | `go.yaml.in/yaml/v3` | MIT and Apache-2.0 | Maintained continuation of `gopkg.in/yaml.v3`. |
| Globs | `github.com/bmatcuk/doublestar/v4` | MIT | `**` globs for include/exclude, which the standard library lacks. |
| CLI | standard library `flag` with subcommands | BSD-3-Clause (Go) | Four commands do not justify a framework. |
| JSON, SARIF, Markdown | standard library | BSD-3-Clause (Go) | SARIF is plain JSON; ddslop defines the few structs it needs. |
| Git | the `git` executable | not linked | `git ls-files` and `git diff`; run as a separate process, so its GPL licence does not apply to ddslop. |

Release archives include a `THIRD_PARTY_NOTICES` file with the licence texts
of all compiled-in dependencies (required by MIT, BSD and Apache-2.0 for
binary distribution), generated with `go-licenses` in the release pipeline.

### Written in-house

| Component | Approach | Size estimate |
| --- | --- | --- |
| MinHash + LSH banding | 128 seeded hashes, configurable bands and rows | ~150 lines |
| Structure sequence | pre-order node kinds, close and leaf symbols | ~60 lines |
| Winnowing | MOSS winnowing over canonical token k-grams | ~80 lines |
| Sequence alignment | Myers' diff bounded by the threshold, with traceback | ~150 lines |
| Near-miss families | value-anchored alignment, agreement, star clustering | ~300 lines |
| Local alignment | Smith-Waterman over token sequences | ~60 lines |
| Suffix array + LCP | prefix doubling, Kasai's LCP and lcp-interval maximal repeats over statement symbols | ~150 lines |
| Block clones | statement symbols, overlap and coverage filters, run-local differences | ~200 lines |
| Syntax-unit snapping | trim winnowing regions to complete sibling statements | ~80 lines |
| Anti-unification, scope analysis, scoring | ddslop's core | most of the code |
| SARIF writer | minimal SARIF 2.1.0 structs | ~100 lines |

### Alternatives considered

Parsing:

| Option | Pros | Cons | Verdict |
| --- | --- | --- | --- |
| **go-tree-sitter (official)** | official, current grammars, query language | cgo: cross-compiling needs a C toolchain per target | **selected** |
| `smacker/go-tree-sitter` | bundles many grammars in one module | community fork, lags upstream, also cgo | rejected |
| `odvcencio/gotreesitter` (pure Go) | no cgo, trivial cross-compiling | young, grammar compatibility unproven | re-evaluate if cgo becomes a burden |
| tree-sitter via WASM (wazero) | no cgo, sandboxed | slower, more moving parts, grammars as WASM blobs | fallback option |
| Native parsers per language (`go/ast`, TS compiler, `syn`) | most precise | three toolchains, TS and Rust not available in Go | rejected |

MinHash and LSH:

| Option | Pros | Cons | Verdict |
| --- | --- | --- | --- |
| **in-house** | full control of hashing, banding and signature reuse; ~150 lines | must be tested | **selected** |
| `ekzhu/minhash-lsh` | known, MIT | no release in years | reference only |
| `stillmatic/minhash-lsh` | generics, maintained fork of ekzhu | another dependency for little code | reference only |
| `dgryski/go-minhash` | also bottom-k sketches | small, low activity | rejected |
| `FrogoAI/lsh` | newer, string dedup focus | string-oriented, not tree shingles | rejected |

Similarity verification:

| Option | Pros | Cons | Verdict |
| --- | --- | --- | --- |
| **Myers' diff on structure sequences** | O((n+m)·D), bounded by the threshold so dissimilar pairs stop early; gives the alignment | approximates tree edit distance | **selected** |
| Zhang-Shasha tree edit distance | exact on trees | O(n²) and more per pair; no early exit | rejected after the sequence approach worked |
| APTED port | fastest exact tree edit distance | large, intricate port | rejected |
| C++ `tree-similarity` via cgo | reference APTED | more cgo, C++ toolchain | rejected |

Call graph:

| Option | Pros | Cons | Verdict |
| --- | --- | --- | --- |
| **x/tools in-process (Go)** | precise, no external tool | needs Go toolchain at runtime | **selected for Go** |
| **SCIP index as optional input** | precise for all languages | indexer must run separately | **selected, optional** |
| **name-based from tree-sitter** | always available | imprecise for methods | **selected as fallback** |
| run SCIP indexers from ddslop | precise, automatic | breaks single-binary goal, needs Node and rust-analyzer | rejected |
| LSP servers (gopls, tsserver, rust-analyzer) | precise | slow, stateful, external processes | rejected |

CLI and config:

| Option | Pros | Cons | Verdict |
| --- | --- | --- | --- |
| **standard `flag`** | zero dependencies | manual subcommand dispatch | **selected** |
| cobra / urfave/cli | completions, help generation | dependency weight for four commands | revisit if the CLI grows |
| **YAML config** | linter convention (golangci-lint, markdownlint) | needs a library | **selected** |
| TOML / JSON config | TOML is pleasant; JSON is stdlib | less familiar for linters; JSON has no comments | rejected |

Existing tools, for comparison and benchmarking rather than as dependencies:

| Tool | Approach | Gap ddslop fills |
| --- | --- | --- |
| `mibk/dupl` (in golangci-lint) | suffix tree over serialised Go ASTs | Go only, ignores values, no suggestions. ddslop borrows its maximal-repeat search (as a suffix array), syntax-unit snapping and node-based size |
| jscpd | token-based, many languages | types 1–2 only, matches cross syntax boundaries |
| PMD CPD | token-based | same as jscpd |
| `mizchi/similarity` | tree-sitter + APTED (TSED) for TS and Rust | detection only; no refactoring candidates, agent output or flows |

## Build and distribution

go-tree-sitter and go-sqlite3 use cgo, so the binary includes the C
tree-sitter runtime, grammars and SQLite. It is still one file with no
runtime dependencies.

Built, following pruner's release setup:

- **CI** (`.github/workflows/ci.yml`): golangci-lint and markdownlint;
  tests with the race detector and the coverage gate on Linux and macOS;
  an end-to-end smoke test of the built binary (`scripts/smoke-test.sh`);
  ddslop on its own code with no baseline, both the built binary (with
  `--tests`, so test code too, and the stricter `--min-nodes 30` and
  `--min-block-nodes 80`) and the latest release through the action (its
  defaults, as users run it), failing on any candidate; the action uploads
  its SARIF to code scanning, so pull requests carry the same annotations
  as users'. Pull requests from forks and Dependabot,
  whose token cannot upload, and `upload-sarif: "false"` get workflow annotations from the
  SARIF instead, unless `annotate: "false"`, which leaves the exit code
  and the SARIF report only. The action job also runs the action on a
  sample with a renamed copy, whole and in diff mode on a sample history,
  with `fail: "false"` and `annotate: "false"` where it finds the copy:
  a failed step, even one allowed to fail, puts an error on every pull
  request's checks, so those runs report through `exit-code` and the
  SARIF report instead. Its run under a duplication limit annotates, as
  warnings, so the annotation code runs; no run takes the `exit 1` that
  fails a job on candidates.
  The repository has the ddslop skill
  installed for Claude Code and Codex (`ddslop init --claude --codex`).
- **Releases** (`.github/workflows/release.yml`, on `vX.Y.Z` tags): Linux and
  macOS binaries for x86_64 and aarch64, built with cgo and each
  platform's C compiler on GitHub runners. aarch64 Linux is cross-compiled
  with `gcc-aarch64-linux-gnu` and x86_64 macOS with `clang -arch x86_64`;
  the native builds are smoke-tested. Each archive holds the binary,
  `LICENSE`, `THIRD_PARTY_NOTICES.md` (generated by `scripts/notices.sh`)
  and `README.md`; `checksums.txt` lists their SHA-256 sums.
- **`install.sh`**: downloads the release for the platform, verifies its
  checksum, installs to `~/.local/bin` and, inside a Git repository, runs
  `ddslop init` for the chosen agents.
- **`go install`** works for developers with a C compiler.

Not yet: Windows (tests assume Unix paths in places; `install.ps1` comes
with it), static musl Linux binaries, a Homebrew tap and a container image.

If cgo cross-compiling proves too costly, the parsing layer sits behind
`internal/parse`, so swapping to a pure-Go or WASM tree-sitter runtime does
not touch the algorithms.

## Package layout

Implemented so far: `main.go`, `internal/cli`, `internal/unit`,
`internal/lang/rust`, `internal/clone` (which also holds the type and
constant detectors), `internal/simplify`, `internal/flow`,
`internal/similarity`, `internal/source`, `internal/index`,
`internal/baseline`, `internal/integrate`, `internal/report` and
`internal/testutil`. The rest is planned.

```text
main.go              entry point; calls internal/cli (kept at the root so
                     `go install github.com/heikki-laitala/ddslop@latest` works)
internal/cli/        flag parsing, orchestration, exit codes
internal/unit/       the language-neutral unit and leaf types
internal/lang/       language adapters (golang, typescript, rust), and tsfile:
                     TypeScript files by name, without a parser
internal/parse/      tree-sitter parsing and unit extraction
internal/clone/      hashing, LSH, verification, grouping
internal/unify/      anti-unification and hole classification
internal/refactor/   scope analysis, control flow, placement, scoring
internal/detect/     stdlib detector
internal/simplify/   dead code, pass-through wrappers, single-impl traits
internal/flow/       symbol index, call graph, entry points, slices
internal/similarity/ MinHash/LSH, pq-grams, winnowing, Zhang-Shasha, Smith-Waterman
internal/report/     text, JSON, Markdown and SARIF output
internal/config/     .ddslop.yaml loading and flag merging
internal/baseline/   fingerprints, baseline file, suppressions
internal/source/     file discovery (git ls-files) and diff ranges (git diff)
internal/index/      SQLite index of extracted units, parallel parsing
internal/testutil/   assertions and fixtures the packages' tests share
```

```mermaid
flowchart TB
    cmd[main.go + internal/cli] --> config[internal/config]
    cmd --> source[internal/source]
    cmd --> clone[internal/clone]
    cmd --> flowpkg[internal/flow]
    cmd --> detect[internal/detect]
    cmd --> baseline[internal/baseline]
    cmd --> report[internal/report]
    clone --> similarity[internal/similarity]
    clone --> parse[internal/parse]
    clone --> unify[internal/unify]
    unify --> refactor[internal/refactor]
    detect --> parse
    flowpkg --> parse
    refactor --> flowpkg
    parse --> lang[internal/lang]
```

## Roadmap

Done so far (Rust only): function units with shape hashes, exact and
renamed clone groups, differences with local-rename detection, generated
file and test code skipping, `check` with text and JSON output and exit
codes, the SQLite index with parallel parsing, and near-miss families
(structure sequences, MinHash/LSH, bounded Myers verification,
value-anchored alignment, agreement filter, clustering), and block clones
(statement-level suffix array). On a 735k-line Rust codebase: about 1.1
seconds with an index, 886 candidates (74 exact, 190 renamed, 502
near-miss families, 120 block clones). Storing sequences and signatures
grew the index from 25 MB to about 100 MB. Remaining for the fragment
layer: winnowing for near-miss blocks, canonicalisation, scope analysis.

Since then: the flow layer by name (parallel flows), baselines, diff mode,
SARIF, the type and constant detectors, the simplification detectors and
frequent small block clones. On the same codebase, warm: about 1.3
seconds, 713 candidates (60 exact, 166 renamed, 189 near-miss families,
131 block clones, 8 parallel flows, 31 duplicate types, 63 duplicate and
41 inlined constants, 6 dead functions, 15 wrappers, 3 single-implementation
traits).

Next: the map layer (see Map layer). Layers, shared helpers and the
flagged pipeline families are built, idioms for error checks,
wrapping and (in Rust) values, and drift from them; the other concerns and deviations follow
once they are measured on the Rust codebases.

1. **v1, fragment layer as a linter:** tree-sitter adapters for all three
   languages, canonicalisation, exact hashing, suffix-array repeats with
   syntax-unit snapping, MinHash/LSH and winnowing,
   verification, anti-unification, scope analysis, `reuse-existing` and
   `extract-common`. CLI with `check`, `baseline`, diff mode, config file,
   suppressions, exit codes, `text`/`json`/`md`/`sarif` output, release
   pipeline for static binaries.
2. **Flow prototype (Go only):** `x/tools` call graph, `net/http`/chi/gin
   entry points, slice extraction and alignment. Validate on a real
   AI-written Go service before generalising.
3. **v2:** optional SCIP input and name-based fallback for all languages,
   `extract-pipeline` and `delete-dead`, duplicate type, literal and stdlib
   detectors.
4. **Later:** code embeddings for type 4 reinvented helpers; data-dependence
   program slicing to sharpen input/output analysis.

## Open questions

- Which web frameworks matter most (decides the order of entry point
  detectors)?
- Is `zig cc` cross-compiling reliable for all tree-sitter grammars, or do
  releases need native runners per OS?
- Default thresholds (minimum lines, similarity, maximum parameters) need
  tuning on real AI-generated codebases.
