# ek

A vim-keyed file tree navigator for the terminal, built with
[Bubble Tea](https://github.com/charmbracelet/bubbletea).

Browse a directory tree with familiar vim motions, search across files with
[ripgrep](https://github.com/BurntSushi/ripgrep), and open files in your
`$EDITOR` or drop into a shell — each in a fresh terminal window.

Each row shows its mode bits and size in a column aligned just past the longest
visible name (directories show `-` for size); the column is hidden
automatically when the terminal is too narrow to fit it.

## Install

```sh
go install git.sr.ht/~klahr/ek@latest
```

This installs the `ek` binary into `$GOBIN` (defaults to `~/go/bin`). Make sure
that directory is on your `$PATH`:

```sh
export PATH="$(go env GOPATH)/bin:$PATH"
```

Pin a specific version with `@vX.Y.Z` instead of `@latest`. To try it without
installing, use `go run git.sr.ht/~klahr/ek@latest`.

### From source

```sh
git clone https://github.com/klahr/ek
cd ek
go build -o ek .
```

This produces an `ek` binary in the current directory. Move it onto your
`$PATH` to use it anywhere.

## Usage

```sh
ek [DIR]
```

Starts in `DIR`, or the current working directory if omitted.

```sh
ek -h   # show help and keybindings
ek -v   # show version
```

## Keys

| Key             | Action                                                    |
| --------------- | --------------------------------------------------------- |
| `j` / `k`       | move down / up                                            |
| `h` / `l`       | collapse or jump to parent / expand or descend            |
| `gg` / `G`      | jump to top / bottom                                      |
| `ctrl-d` / `ctrl-u` | half page down / up                                   |
| `space`         | toggle directory open/closed                              |
| `backspace`     | re-root to the parent directory (go up one level)         |
| `.`             | re-root the tree at the highlighted folder                |
| `p`             | page the highlighted file through `$PAGER` (`less` by default) |
| `enter`         | open a new terminal: shell in a dir, `$EDITOR` on a file  |
| `o`             | open in the OS-associated program (`xdg-open` / `open`)   |
| `y`             | copy the absolute path of the selection to the clipboard  |
| `H`             | toggle hidden files                                       |
| `/`             | filter the current tree by name                           |
| `ctrl-f`        | open the ripgrep search modal                             |
| `r`             | reload the tree                                           |
| `q` / `ctrl-c`  | quit                                                      |

### Filter

Press `/` to filter the current tree by name. Type to narrow the tree live to
matching entries (and their parent folders); navigate with `↑`/`↓` (or
`ctrl-p`/`ctrl-n`). Press `enter` to keep the filter applied and return to
normal navigation, or `esc` to clear it.

### Search

Press `ctrl-f` to open a live, debounced ripgrep search rooted at the current
tree. Type to filter, navigate hits with `↑`/`↓` (or `ctrl-p`/`ctrl-n`), press
`enter` to open the selected match at its line in `$EDITOR`, and `esc` to
cancel.

## Requirements

- **Go** 1.26+ to build.
- **[ripgrep](https://github.com/BurntSushi/ripgrep)** (`rg`) on your `$PATH`
  for the search feature.
- A terminal with a **[Nerd Font](https://www.nerdfonts.com/)** for the file
  and folder glyphs to render correctly.

Colors use the 16 ANSI base colors, so they adapt to your terminal's theme.
The `$EDITOR` and `$TERM` environment variables control which editor and
terminal emulator ek spawns (falling back to `vi` and an inline shell), and
`$PAGER` controls what `p` pages files through (falling back to `less`).
