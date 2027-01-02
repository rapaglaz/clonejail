#compdef clonejail
# Zsh completion for clonejail, printed by "clonejail completion zsh"

# Offers the sessions with one of the given states. It always asks the installed program: running the typed path
# would execute a file of the current directory before Enter.
_clonejail_sessions() {
  local line
  local -a fields sessions
  for line in ${(f)"$(command clonejail list 2>/dev/null)"}; do
    fields=(${=line})
    if (( ${argv[(Ie)${fields[2]}]} )); then
      sessions+=("${fields[1]}:${fields[2]}, ${fields[4]}")
    fi
  done
  if (( $#sessions )); then
    _describe -t sessions 'session' sessions
  else
    _message 'no matching session'
  fi
}

_clonejail_commands() {
  local -a commands
  # Only a download can skip the installation.
  if (( no_install )); then
    _message 'URL'
    return
  fi
  commands=('open:Open a saved session in a new VM')
  # The other commands take no options, so the program refuses them after one.
  if (( ! used )); then
    commands+=(
      'list:Show all sessions'
      'clean:Remove leftovers and old images, keep saved code'
      'purge:Delete one session or all of them with the code'
      'images:Show the images of clonejail'
      'update:Build the image again'
      'doctor:Check the setup, change nothing'
      'completion:Show how to install the completion of a shell'
    )
  fi
  _describe -t commands 'command' commands
}

_clonejail() {
  local -a options
  local -i i=2 count used=0 no_install=0
  options=(
    '--port[Port of the application]:port: '
    '--browser[Browser of the editor]:browser:(chrome chrome-beta firefox firefox-dev none)'
    '--no-install[Skip the dependencies]'
  )
  # The options can be anywhere. Without the complete ones, the command and the session have a fixed position.
  while (( i < CURRENT )); do
    if [[ $words[i] == --no-install ]]; then
      options=(${options:#$words[i]\[*})
      words[i]=()
      (( CURRENT--, used = no_install = 1 ))
    elif [[ $words[i] == --(port|browser) ]] && (( i + 1 < CURRENT )); then
      options=(${options:#$words[i]\[*})
      words[i,i+1]=()
      (( CURRENT -= 2, used = 1 ))
    else
      (( i++ ))
    fi
  done
  if (( CURRENT == 2 )); then
    # They make no sense together with another option.
    if (( ! used )); then
      options+=('(- *)--help[Show the help]' '(- *)--version[Show the version]')
    fi
    _arguments $options '1:command or URL: _clonejail_commands'
    return
  fi
  # The words after clonejail, without an option that waits for its value. The program refuses a surplus one.
  count=$(( CURRENT - 2 ))
  if [[ $words[CURRENT-1] == --(port|browser) ]]; then
    (( count-- ))
  fi
  case $words[2] in
    --port|--browser) _arguments $options '1:command or URL: _clonejail_commands' ;;
    open|reopen)
      options=(${options:#--no-install\[*})
      if (( count <= 2 && ! no_install )); then
        _arguments $options '1:command: ' '2:session: _clonejail_sessions saved interrupted'
      fi
      ;;
    purge)
      if (( ! used )); then
        _arguments '1:command: ' '(--all)2:session: _clonejail_sessions saved interrupted incomplete' '(2)--all[Delete all sessions with their code]'
      fi
      ;;
    clean)
      # Without a dash, --all would be the only offer, and zsh would insert it at the first Tab.
      if (( CURRENT == 3 && ! used )) && [[ $words[CURRENT] == -* ]]; then
        _arguments '1:command: ' '--all[Remove all images of clonejail, keep saved code]'
      fi
      ;;
    completion|completions)
      if (( CURRENT == 3 && ! used )); then
        _arguments '1:command: ' '2:shell:(bash fish zsh)'
      fi
      ;;
    https://*)
      if (( count <= 1 )); then
        _arguments $options '1:URL: '
      fi
      ;;
  esac
}

# As a file in fpath, this is the body of the function that zsh loads at the first Tab. With eval it only registers itself.
if [[ $funcstack[1] == _clonejail ]]; then
  _clonejail "$@"
else
  compdef _clonejail clonejail
fi
