# headless goat

A headless tester for the apps you build, in about 15 MB. It is Go's HTTP client plus an HTML DOM (`golang.org/x/net/html`), its own CSS selector engine and plain HTML form handling. There is no browser and no renderer. When a test asks for it, goat also runs the page's JavaScript on [goja](https://github.com/dop251/goja), a JS engine written in Go, against that same DOM (about 40 MB for a Next.js page).

```sh
go install -trimpath -ldflags="-s -w" .   # → ~/go/bin/goat
cd ~/some-project && goat init http://localhost:5173
goat                                      # run the project's .goat/ tests (from any subdirectory)
goat .goat/home.goat                      # one file
goat -base https://staging.example.com    # override the config
```

Each `.goat` file is one session (its own cookies). Steps run in order and the file stops at the first failure. Exit code is 1 if any file fails.

## Projects

`goat init` creates `.goat/config` and a starter `smoke.goat`. goat finds the nearest `.goat/` from the current directory, the way git finds `.git/`.

```
base    http://localhost:3000
timeout 15s
issues  owner/repo     # set by init from the git remote; delete to keep failures local
```

## Reporting

GitHub issues go through your logged-in `gh` CLI, so goat never sees a token. An issue whose title is already open is never filed twice.

| What happened | Where it goes |
|---|---|
| A test fails (status, text, broken link…) | issue in the project's `issues` repo |
| The server or network can't be reached | nothing filed, since it isn't a site bug |
| goat crashes | `[goat] crash:` issue in zNi0q/headless-goat-issues, with the stack trace |
| A test uses a command goat doesn't have (`hover nav`) | `[goat] request:` issue in zNi0q/headless-goat-issues |
| A typo (`vist /`) | nothing filed; goat prints "did you mean visit?" |
| `goat bug "…"` / `goat request "…"` | filed by hand in zNi0q/headless-goat-issues |

Output is colored on a terminal (green ✓, red ✗, broken status codes in red); set `NO_COLOR=1` to turn it off. Values in `fill` steps are shown as `"•••"` in issues. `-dry` prints what would be filed and `-no-issues` files nothing.

