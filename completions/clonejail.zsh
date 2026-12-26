#compdef clonejail
# Zsh completion for clonejail, installed by "mise run install"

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
  commands=('open:Open a saved session in a new VM')
  # The other commands take no options, so the program refuses them after one.
  if (( $#options == 2 )); then
    commands+=(
      'list:Show all sessions'
      'clean:Remove leftovers, keep saved code'
      'purge:Delete one session or all of them with the code'
      'update:Build the image again'
      'doctor:Check the setup, change nothing'
      'help:Show the help'
      'version:Show the version'
    )
  fi
  _describe -t commands 'command' commands
}

_clonejail() {
  local -a options
  local -i i=2 count
  options=(
    '--port[Port of the application]:port: '
    '--browser[Browser of the editor]:browser:(chrome chrome-beta firefox firefox-dev none)'
  )
  # The options can be anywhere. Without those that have a value, the command and the session have a fixed position.
  while (( i + 1 < CURRENT )); do
    if [[ $words[i] == --(port|browser) ]]; then
      options=(${options:#$words[i]\[*})
      words[i,i+1]=()
      (( CURRENT -= 2 ))
    else
      (( i++ ))
    fi
  done
  if (( CURRENT == 2 )); then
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
      if (( count <= 2 )); then
        _arguments $options '1:command: ' '2:session: _clonejail_sessions saved interrupted'
      fi
      ;;
    purge)
      if (( $#options == 2 )); then
        _arguments '1:command: ' '(--all)2:session: _clonejail_sessions saved interrupted incomplete' '(2)--all[Delete all sessions with their code]'
      fi
      ;;
    https://*)
      if (( count <= 1 )); then
        _arguments $options '1:URL: '
      fi
      ;;
  esac
}

_clonejail "$@"
