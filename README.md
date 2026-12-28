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

