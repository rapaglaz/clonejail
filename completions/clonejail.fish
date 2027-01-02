# Fish completion for clonejail, printed by "clonejail completion fish"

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

# Prints the command or URL and the session, which come before the cursor, without the options. These can be anywhere.
# Fails when the value of the last option is missing.
function __clonejail_words
    set -l words (commandline -opc)
    set -e words[1]
    while set -q words[1]
        if contains -- $words[1] --port --browser
            set -q words[2]; or return 1
            set -e words[1..2]
        else if test $words[1] = --no-install
            set -e words[1]
        else
            printf '%s\n' $words[1]
            set -e words[1]
        end
    end
end

# Only a download can skip the installation, so the program refuses open together with this option.
function __clonejail_no_install
    contains -- --no-install (commandline -opc)
end

function __clonejail_wants_command
    __clonejail_no_install; and return 1
    set -l words (__clonejail_words); and test (count $words) -eq 0
end

function __clonejail_wants_saved
    __clonejail_no_install; and return 1
    set -l words (__clonejail_words); and test (count $words) -eq 1; and contains -- $words[1] open reopen
end

# The program refuses the options for purge, clean and completion, so nothing can be between the two words.
function __clonejail_wants_word_of
    set -l words (commandline -opc)
    test (count $words) -eq 2; and test $words[2] = $argv[1]
end

# True when the given option can follow, or when its value is missing. Fish asks this condition for the value too.
function __clonejail_wants_option
    # The program does not accept --option=value.
    string match -q -- '--*=*' (commandline -ct); and return 1
    set -l words (__clonejail_words)
    set -l missing $status
    switch "$words[1]"
        case ''
        case 'https://*'
            test (count $words) -le 1; or return 1
        case open reopen
            test (count $words) -le 2; or return 1
            test $argv[1] = --no-install; and return 1
            __clonejail_no_install; and return 1
        case '*'
            return 1
    end
    set -l typed (commandline -opc)
    contains -- $argv[1] $typed[1..-2]; and return 1
    # This option has no value that could still be missing.
    test $argv[1] = --no-install; and __clonejail_no_install; and return 1
    test $missing -eq 0; or test $typed[-1] = $argv[1]
end

complete -c clonejail -f
complete -c clonejail -n __clonejail_wants_command -a open -d 'Open a saved session in a new VM'
complete -c clonejail -n __fish_is_first_arg -a list -d 'Show all sessions'
complete -c clonejail -n __fish_is_first_arg -a clean -d 'Remove leftovers and old images, keep saved code'
complete -c clonejail -n __fish_is_first_arg -a purge -d 'Delete one session or all of them with the code'
complete -c clonejail -n __fish_is_first_arg -a images -d 'Show the images of clonejail'
complete -c clonejail -n __fish_is_first_arg -a update -d 'Build the image again'
complete -c clonejail -n __fish_is_first_arg -a doctor -d 'Check the setup, change nothing'
complete -c clonejail -n __fish_is_first_arg -a completion -d 'Show how to install the completion of a shell'
complete -c clonejail -n __fish_is_first_arg -s h -l help -d 'Show the help'
complete -c clonejail -n __fish_is_first_arg -l version -d 'Show the version'
complete -c clonejail -n __clonejail_wants_saved -a '(__clonejail_sessions saved interrupted)'
complete -c clonejail -n '__clonejail_wants_word_of purge' -a '(__clonejail_sessions saved interrupted incomplete)'
complete -c clonejail -n '__clonejail_wants_word_of purge' -l all -d 'Delete all sessions with their code'
complete -c clonejail -n '__clonejail_wants_word_of clean' -l all -d 'Remove all images of clonejail, keep saved code'
complete -c clonejail -n '__clonejail_wants_word_of completion; or __clonejail_wants_word_of completions' -a 'bash zsh fish'
complete -c clonejail -n '__clonejail_wants_option --port' -l port -x -d 'Port of the application'
complete -c clonejail -n '__clonejail_wants_option --browser' -l browser -x -a 'chrome chrome-beta firefox firefox-dev none' -d 'Browser of the editor'
complete -c clonejail -n '__clonejail_wants_option --no-install' -l no-install -d 'Skip the dependencies'
