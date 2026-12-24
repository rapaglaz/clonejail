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

function __clonejail_wants_port
    set -l words (commandline -opc)
    if contains -- --port $words
        return 1
    end
    if string match -q 'https://*' -- "$words[2]"
        test (count $words) -eq 2
    else
        test (count $words) -eq 3; and contains -- $words[2] open reopen
    end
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
complete -c clonejail -n __clonejail_wants_port -l port -x -d 'Port of the application'
