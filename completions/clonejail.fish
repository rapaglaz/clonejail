# Fish completion for clonejail, installed by "mise run install"

# Offers the sessions with one of the given states. It always asks the installed program: running the typed path
# would execute a file of the current directory before Enter.
function __clonejail_sessions
    for line in (command clonejail list 2>/dev/null)
        set -l fields (string split -n ' ' -- $line)
        if contains -- "$fields[2]" $argv
            printf '%s\t%s, %s\n' $fields[1] $fields[2] $fields[4]
        end
    end
end

# True when the command is one of the arguments and nothing follows it yet
function __clonejail_wants_session
    set -l words (commandline -opc)
    test (count $words) -eq 2; and contains -- $words[2] $argv
end

# True when the given option can follow, or when its value is missing. Fish asks this condition for the value too.
function __clonejail_wants_option
    # The program does not accept --option=value.
    string match -q -- '--*=*' (commandline -ct); and return 1
    set -l words (commandline -opc)
    set -l first 3
    if not string match -q 'https://*' -- "$words[2]"
        contains -- "$words[2]" open reopen; or return 1
        # The program takes the name of the session before the options.
        string match -q -- '-*' "$words[3]"; and return 1
        set first 4
    end
    test (count $words) -ge (math $first - 1); or return 1
    # Each option has one value, so an odd number of words means that a value is missing.
    set -l options $words[$first..-1]
    if test (math (count $options) % 2) -eq 1
        test "$options[-1]" = $argv[1]
        return
    end
    not contains -- $argv[1] $options
end

complete -c clonejail -f
complete -c clonejail -n __fish_is_first_arg -a open -d 'Open a saved session in a new VM'
complete -c clonejail -n __fish_is_first_arg -a list -d 'Show all sessions'
complete -c clonejail -n __fish_is_first_arg -a clean -d 'Remove leftovers, keep saved code'
complete -c clonejail -n __fish_is_first_arg -a purge -d 'Delete one session or all of them with the code'
complete -c clonejail -n __fish_is_first_arg -a update -d 'Build the image again'
complete -c clonejail -n __fish_is_first_arg -a doctor -d 'Check the setup, change nothing'
complete -c clonejail -n __fish_is_first_arg -a help -d 'Show the help'
complete -c clonejail -n __fish_is_first_arg -a version -d 'Show the version'
complete -c clonejail -n '__clonejail_wants_session open reopen' -a '(__clonejail_sessions saved interrupted)'
complete -c clonejail -n '__clonejail_wants_session purge' -a '(__clonejail_sessions saved interrupted incomplete)'
complete -c clonejail -n '__clonejail_wants_session purge' -l all -d 'Delete all sessions with their code'
complete -c clonejail -n '__clonejail_wants_option --port' -l port -x -d 'Port of the application'
complete -c clonejail -n '__clonejail_wants_option --browser' -l browser -x -a 'chrome chrome-beta firefox firefox-dev none' -d 'Browser of the editor'
