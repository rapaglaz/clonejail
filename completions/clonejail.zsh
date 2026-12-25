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

_clonejail() {
  local curcontext=$curcontext state
  local -a line commands options
  local -A opt_args
  commands=(
    'open:Open a saved session in a new VM'
    'list:Show all sessions'
    'clean:Remove leftovers, keep saved code'
    'purge:Delete one session or all of them with the code'
    'update:Build the image again'
    'doctor:Check the setup, change nothing'
    'help:Show the help'
    'version:Show the version'
  )
  options=(
    '--port[Port of the application]:port: '
    '--browser[Browser of the editor]:browser:(chrome chrome-beta firefox firefox-dev none)'
  )
  _arguments -C '1:command or URL:->command' '*::argument:->argument' && return
  if [[ $state == command ]]; then
    _describe -t commands 'command' commands
    return
  fi
  case $words[1] in
    open|reopen)
      # The program takes the name of the session before the options.
      (( CURRENT > 2 )) && [[ $words[2] != -* ]] || options=()
      _arguments '1:session: _clonejail_sessions saved interrupted' $options
      ;;
    purge) _arguments '(--all)1:session: _clonejail_sessions saved interrupted incomplete' '(1)--all[Delete all sessions with their code]' ;;
    https://*) _arguments $options ;;
  esac
}

_clonejail "$@"
