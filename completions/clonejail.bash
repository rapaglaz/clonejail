# shellcheck shell=bash
# Bash completion for clonejail, printed by "clonejail completion bash"
# It must work in bash 3.2, because macOS has no newer one.

# Adds the sessions with one of the given states. It always asks the installed program: running the typed path
# would execute a file of the current directory before Enter.
_clonejail_sessions() {
    local name state wanted
    while read -r name state _; do
        for wanted in "$@"; do
            [[ $state != "$wanted" ]] || offers+=("$name")
        done
    done <<<"$(command clonejail list 2>/dev/null)"
}

# Offers the files for the target of a redirection.
_clonejail_files() {
    # Without an offer, Bash then completes files itself. Bash 3.2 has no compopt.
    ! compopt -o default 2>/dev/null || return 0
    local path
    while read -r path; do
        [[ -n $path ]] || continue
        [[ ! -d $path ]] || path+=/
        # Only the new part gets quotes, because the typed one can start with ~
        COMPREPLY+=("$1$(printf %q "${path:${#1}}")")
    done <<<"$(compgen -f -- "$1")"
}

_clonejail() {
    local IFS=$' \t\n'
    # Bash splits a URL at its colon, so the words come from the line.
    local redirection='^([0-9]*|&)[<>]+[|&]?'
    local line=${COMP_LINE:0:COMP_POINT} current='' command='' waiting='' options=' --port --browser --no-install '
    local -a words offers
    local -i i last count=0 used=0 no_install=0
    COMPREPLY=()
    offers=()
    read -r -a words <<<"$line"
    last=${#words[@]}
    if [[ $line != *[[:space:]] ]]; then
        last+=-1
        current=${words[last]}
    fi
    if [[ $current =~ $redirection ]]; then
        _clonejail_files "${current:${#BASH_REMATCH[0]}}"
        return 0
    fi

    # The options can be anywhere. The program refuses a repeated one.
    for ((i = 1; i < last; i++)); do
        case ${words[i]} in
        --port | --browser | --no-install)
            [[ $options == *" ${words[i]} "* ]] || return 0
            options=${options/ ${words[i]} / }
            used=1
            if [[ ${words[i]} == --no-install ]]; then
                no_install=1
            elif ((i + 1 == last)); then
                waiting=${words[i]}
            else
                i+=1
            fi
            ;;
        *)
            # The program does not see a redirection. Its target can be the next word.
            if [[ ${words[i]} =~ $redirection ]]; then
                [[ ${words[i]} == "${BASH_REMATCH[0]}" ]] || continue
                i+=1
                ((i == last)) || continue
                _clonejail_files "$current"
                return 0
            fi
            ((count)) || command=${words[i]}
            count+=1
            ;;
        esac
    done

    # The program refuses a surplus word, and options for the other commands.
    case $command in
    '') ;;
    https://*) ((count == 1)) || return 0 ;;
    open | reopen)
        ((count <= 2 && ! no_install)) || return 0
        options=${options/ --no-install / }
        ;;
    purge | clean | completion | completions)
        ((count == 1 && ! used)) || return 0
        options=''
        [[ $command != purge && $command != clean ]] || options=--all
        ;;
    *) return 0 ;;
    esac

    if [[ $waiting == --browser ]]; then
        offers=(chrome chrome-beta firefox firefox-dev none)
    elif [[ -n $waiting ]]; then
        return 0
    elif [[ $current == -* ]]; then
        read -r -a offers <<<"$options"
        ((count || used)) || offers+=(--help --version)
    elif ((count == 0)); then
        # Only a download can skip the installation, and the other commands take no options.
        ((no_install)) || offers=(open)
        ((used)) || offers+=(list clean purge images update doctor completion)
    elif ((count == 1)); then
        case $command in
        open | reopen) _clonejail_sessions saved interrupted ;;
        purge) _clonejail_sessions saved interrupted incomplete ;;
        completion | completions) offers=(bash zsh fish) ;;
        esac
    fi

    # Not with compgen -W, because it would expand a $(command) in a name.
    ((${#offers[@]})) || return 0
    local offer
    for offer in "${offers[@]}"; do
        [[ $offer != "$current"* ]] || COMPREPLY+=("$offer")
    done
}

complete -F _clonejail clonejail
