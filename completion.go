package main

import (
	"fmt"
	"strings"
)

// commands that take a folder, a grave, or nothing we can complete.
var (
	folderCommands = []string{"why", "autopsy", "bury", "spare", "move"}
	graveCommands  = []string{"visit", "exhume", "raise", "repack", "check"}
	eitherCommands = []string{"seance"}
	plainCommands  = []string{"scan", "omens", "list", "family", "stats", "obituary", "share", "completion", "help", "version"}
)

func allCommands() string {
	var all []string
	for _, c := range [][]string{plainCommands, folderCommands, graveCommands, eitherCommands} {
		all = append(all, c...)
	}
	return strings.Join(all, " ")
}

const bashCompletion = `# bash completion for graveyard
_graveyard() {
  local cur="${COMP_WORDS[COMP_CWORD]}" cmd="${COMP_WORDS[1]}"
  COMPREPLY=()
  if [ "$COMP_CWORD" -eq 1 ]; then
    COMPREPLY=($(compgen -W "@ALL@ --plain" -- "$cur"))
    return
  fi
  local IFS=$'\n'
  case " @GRAVE@ @EITHER@ " in
    *" $cmd "*) [ "$COMP_CWORD" -eq 2 ] && COMPREPLY=($(compgen -W "$(graveyard __graves 2>/dev/null)" -- "$cur")) ;;
  esac
  case " @FOLDER@ @EITHER@ " in
    *" $cmd "*) compopt -o filenames 2>/dev/null; COMPREPLY+=($(compgen -d -- "$cur")) ;;
  esac
  case "$cmd" in
    completion) COMPREPLY=($(compgen -W $'bash\nzsh\nfish\npowershell' -- "$cur")) ;;
    scan) COMPREPLY=($(compgen -W $'-v\n--json' -- "$cur")) ;;
    list|stats) COMPREPLY=($(compgen -W "--json" -- "$cur")) ;;
    share) COMPREPLY=($(compgen -W $'--hide-names\n--style\n--upload\n-o' -- "$cur")) ;;
    obituary) COMPREPLY=($(compgen -W $'--hide-names\n--style' -- "$cur")) ;;
  esac
  case "${COMP_WORDS[COMP_CWORD-1]}" in
    --style) COMPREPLY=($(compgen -W $'night\nfog\nsnow\nblood-moon' -- "$cur")) ;;
  esac
}
complete -F _graveyard graveyard
`

const zshCompletion = `#compdef graveyard
_graveyard() {
  if (( CURRENT == 2 )); then
    compadd -- @ALL@ --plain
    return
  fi
  if [[ $words[CURRENT-1] == --style ]]; then
    compadd -- night fog snow blood-moon
    return
  fi
  case $words[2] in
    @GRAVEBAR@) (( CURRENT == 3 )) && compadd -- ${(f)"$(graveyard __graves 2>/dev/null)"} ;;
    @EITHERBAR@) compadd -- ${(f)"$(graveyard __graves 2>/dev/null)"}; _files -/ ;;
    @FOLDERBAR@) _files -/ ;;
    completion) compadd -- bash zsh fish powershell ;;
    scan) compadd -- -v --json ;;
    list|stats) compadd -- --json ;;
    share) compadd -- --hide-names --style --upload -o ;;
    obituary) compadd -- --hide-names --style ;;
  esac
}
if [ "$funcstack[1]" = "_graveyard" ]; then _graveyard "$@"; else compdef _graveyard graveyard; fi
`

const fishCompletion = `# fish completion for graveyard
complete -c graveyard -f
complete -c graveyard -n __fish_use_subcommand -a "@ALL@"
complete -c graveyard -n __fish_use_subcommand -l plain
complete -c graveyard -n "__fish_seen_subcommand_from @GRAVE@ @EITHER@" -a "(graveyard __graves 2>/dev/null)"
complete -c graveyard -n "__fish_seen_subcommand_from @FOLDER@ @EITHER@" -a "(__fish_complete_directories)"
complete -c graveyard -n "__fish_seen_subcommand_from completion" -a "bash zsh fish powershell"
complete -c graveyard -n "__fish_seen_subcommand_from scan" -s v
complete -c graveyard -n "__fish_seen_subcommand_from scan list stats" -l json
complete -c graveyard -n "__fish_seen_subcommand_from share obituary" -l hide-names
complete -c graveyard -n "__fish_seen_subcommand_from share obituary" -l style -x -a "night fog snow blood-moon"
complete -c graveyard -n "__fish_seen_subcommand_from share" -l upload
complete -c graveyard -n "__fish_seen_subcommand_from share" -s o -r -F
`

const powershellCompletion = `# PowerShell completion for graveyard
Register-ArgumentCompleter -Native -CommandName graveyard -ScriptBlock {
  param($word, $ast, $cursor)
  $words = @($ast.CommandElements | ForEach-Object { $_.ToString() })
  $at = if ($word -eq '') { $words.Count } else { $words.Count - 1 }
  if ($at -eq 1) { $options = '@ALL@ --plain' -split ' ' }
  elseif ($words[$at - 1] -eq '--style') { $options = 'night', 'fog', 'snow', 'blood-moon' }
  elseif (('@GRAVE@ @EITHER@' -split ' ') -contains $words[1]) { $options = @(graveyard __graves 2>$null) }
  elseif ($words[1] -eq 'completion') { $options = 'bash', 'zsh', 'fish', 'powershell' }
  elseif ($words[1] -eq 'scan') { $options = '-v', '--json' }
  elseif (('list', 'stats') -contains $words[1]) { $options = , '--json' }
  elseif ($words[1] -eq 'share') { $options = '--hide-names', '--style', '--upload', '-o' }
  elseif ($words[1] -eq 'obituary') { $options = '--hide-names', '--style' }
  else { $options = @() }
  $options | Where-Object { $_ -like "$word*" } | ForEach-Object {
    [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_)
  }
}
`

func completion(shell string) error {
	script := map[string]string{"bash": bashCompletion, "zsh": zshCompletion, "fish": fishCompletion, "powershell": powershellCompletion}[shell]
	if script == "" {
		return fmt.Errorf("usage: graveyard completion <bash, zsh, fish or powershell>")
	}
	fmt.Print(strings.NewReplacer("@ALL@", allCommands(),
		"@FOLDER@", strings.Join(folderCommands, " "), "@GRAVE@", strings.Join(graveCommands, " "), "@EITHER@", strings.Join(eitherCommands, " "),
		"@FOLDERBAR@", strings.Join(folderCommands, "|"), "@GRAVEBAR@", strings.Join(graveCommands, "|"), "@EITHERBAR@", strings.Join(eitherCommands, "|"),
	).Replace(script))
	return nil
}
