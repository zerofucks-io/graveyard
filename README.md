# 🪦 Graveyard

**Built with ZeroFucks**

Find your dead projects, read their tombstones, and bury them without losing anything.

![A cemetery drawn by graveyard share](docs/cemetery.png)

## Install

Download, unpack and run. You need git, and nothing else.

| | |
|---|---|
| **Windows** | [x64](https://github.com/zerofucks-io/graveyard/releases/latest/download/graveyard-windows-x64.zip) · [ARM](https://github.com/zerofucks-io/graveyard/releases/latest/download/graveyard-windows-arm64.zip) |
| **macOS** | [Apple silicon](https://github.com/zerofucks-io/graveyard/releases/latest/download/graveyard-macos-apple-silicon.tar.gz) · [Intel](https://github.com/zerofucks-io/graveyard/releases/latest/download/graveyard-macos-intel.tar.gz) |
| **Linux** | [x64](https://github.com/zerofucks-io/graveyard/releases/latest/download/graveyard-linux-x64.tar.gz) · [ARM](https://github.com/zerofucks-io/graveyard/releases/latest/download/graveyard-linux-arm64.tar.gz) |

The builds aren't signed, so Windows and macOS may warn you the first time. Checksums are in each [release](https://github.com/zerofucks-io/graveyard/releases).

With Go installed, this works too:

```sh
go install github.com/zerofucks-io/graveyard@latest
```

No folders to name and no config. It finds your local drives itself.

## Commands

| Command | What it does |
|---|---|
| `graveyard` | find the dead, then bury or spare them |
| `graveyard scan [-v]` | just list them (`-v` adds what was skipped and what is alive) |
| `graveyard why <folder>` | explain the verdict on a folder |
| `graveyard autopsy <folder>` | how a project lived and died: its pulse, best day, last words and loose ends |
| `graveyard omens` | which of your living projects are next, and how long they have |
| `graveyard bury <folder>` | bury one project |
| `graveyard list` | show what is buried |
| `graveyard visit <name>` | read a buried project's tombstone and see what is in the grave |
| `graveyard exhume <name> <file>` | copy one file or folder out of a grave, without raising it |
| `graveyard raise <name>` | put it back where it was |
| `graveyard spare <folder>` | never ask about it again |
| `graveyard stats` | the coroner's report: lifespans, weapon of choice, deadliest month |
| `graveyard share [--hide-names] [--upload]` | draw your cemetery as a PNG, buried projects included |

`--upload` sends only that picture to imgbb, after asking. It needs your own key in `IMGBB_API_KEY`.

## How it avoids burying your machine

- **Looks only where your work is.** OS folders, hidden folders, package caches, package-manager installs, apps, SDKs, cloud-sync folders, network shares and pendrives are skipped.
- **Knows whose it is.** Repos with no commit under your git email are listed as strangers. Folders without git are marked for you to check.
- **Dead means six months** without a commit or an edit to a file git doesn't ignore.
- **Old isn't dead if it's used.** Running processes, services, scheduled tasks, startup items, `PATH`, shell setup, links, editable Python installs, Docker mounts and other projects that point into it (`file:../lib`, `replace => ../x`) all block burial. If Docker is installed but not running, you get a warning instead.
- **Runs nothing it finds.** A repo's own git config can't make a scan start a program or fetch anything.
- **Verify, then delete.** The archive is written, read back and compared by SHA-256, and the folder is checked for changes before it goes. There is no "bury all". If the power goes out halfway, the next run finishes or undoes the burial.
- **Leaves out only what can be rebuilt:** git ignores it, tracks nothing in it, and the file that recreates it exists. `.env`, data, stashes and uncommitted work are kept.

## Stacks

Go, Rust, Python, Jupyter, JavaScript, TypeScript, Java, Kotlin, Scala, Groovy, Clojure, C, C++, C#, F#, Visual Basic, Swift, Objective-C, Ruby, PHP, Perl, Lua, R, Julia, Dart, Elixir, Erlang, Haskell, OCaml, Nim, Zig, Crystal, D, Elm, Solidity, Verilog, VHDL, Assembly, Shell, PowerShell, SQL, Terraform, Nix, GDScript, Fortran, Vue, Svelte and more, plus common frameworks.

## Know the limits

- Archives live in `~/.graveyard` (set `GRAVEYARD_HOME` to move it). They are **not encrypted** and **not a backup**.
- Extended attributes and file ownership are not preserved. Hard links come back as separate copies.
- Processes of other users are not visible without admin rights.
- No check can find every use of a folder, such as a script on another machine.
- Folders with sockets, unreadable files, mounted drives or linked git worktrees are refused.

## Credits

The picture uses [Cinzel](https://github.com/NDISCOVER/Cinzel) and [EB Garamond](https://github.com/octaviopardo/EBGaramond12), both under the SIL Open Font License (see `internal/share/fonts`).

## License

[MIT](LICENSE)
