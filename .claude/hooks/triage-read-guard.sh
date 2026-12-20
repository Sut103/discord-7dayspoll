#!/usr/bin/env bash
set -u

storage_rule='/tmp/triage-issue-labels.*/untrusted'
storage_parent=${storage_rule%/*/*}
storage_leaf=${storage_rule##*/}
storage_run_prefix=${storage_rule#"$storage_parent"/}
storage_run_prefix=${storage_run_prefix%%\**}
storage_name=${storage_run_prefix%.}

deny() {
  printf '%s\n' "triage-read-guard: blocked. This session may not read the issue text that $storage_name saves under $storage_rule/. Only the issue-label-classifier subagent may read it." >&2
  exit 2
}

shopt -s nullglob
storage=($storage_rule)
shopt -u nullglob

IFS= read -r -d '' input || :

# Without any storage directory there is nothing to read; fetching and printing in one command is outside this guard.
[ "${#storage[@]}" -eq 0 ] && exit 0

command -v jq > /dev/null 2>&1 || deny

roots=()
for d in "${storage[@]}"; do
  roots+=("$d")
  c=$(cd -- "$d" 2> /dev/null && pwd -P) && roots+=("$c")
done

program='
def variable_start: "\u0001";
def variable_end: "\u0002";
def unknown_mark: "\u0003";
def lexer_marks: "[\u0001-\u0003]";
def storage_roots: $ARGS.positional;
def is_identifier: test("^[A-Za-z_][A-Za-z0-9_]*$");

def path_parts: split("/") | map(select(. != ""));
def is_run_dir_name: startswith($storage_run_prefix) and length > ($storage_run_prefix | length);
def matches_storage_rule:
  path_parts as $p | ($storage_parent | path_parts) as $parent | ($parent | length) as $n
  | ($p | length) > $n + 1 and $p[:$n] == $parent and ($p[$n] | is_run_dir_name) and $p[$n + 1] == $storage_leaf;
def matches_storage_rule_ancestor:
  path_parts as $p | ($storage_parent | path_parts) as $parent | ($parent | length) as $n
  | (($p | length) <= $n and $p == $parent[:($p | length)])
    or (($p | length) == $n + 1 and $p[:$n] == $parent and ($p[$n] | is_run_dir_name));

def normalize($base):
  (if startswith("/") then . elif $base == null then null else $base + "/" + . end)
  | if . == null then null else
      split("/")
      | reduce .[] as $part ([];
          if $part == "" or $part == "." then . elif $part == ".." then .[:-1] else . + [$part] end)
      | "/" + join("/")
    end;

def is_within($path; $dir): $dir == "/" or $path == $dir or ($path | startswith($dir + "/"));
def in_storage: . as $path | matches_storage_rule or any(storage_roots[]; is_within($path; .));
def is_storage_ancestor: . as $path | matches_storage_rule_ancestor or any(storage_roots[]; is_within(.; $path));

def glob_chars: "[*?\\[{]";
# Brace expansion only picks characters already in the word, so it can form ".." only from two or more dots.
def may_leave_static_prefix($parts; $first_glob):
  ($parts[$first_glob:] | join("/")) as $rest
  | ($first_glob == 0 and ($parts | length) > 1 and ($parts[0] | contains("{")))
    or any($parts[$first_glob:][]; . == "..")
    or (($rest | contains("{")) and ([$rest | match("[.]"; "g")] | length) >= 2);
def glob_static_prefix:
  . as $pattern | split("/") as $parts
  | ([range(0; $parts | length) | select($parts[.] | test(glob_chars))] | .[0]) as $first_glob
  | if $first_glob == null then {prefix: $pattern, unbounded: false}
    else {prefix: ($parts[:$first_glob] | join("/") | if . == "" and ($pattern | startswith("/")) then "/" else . end),
          unbounded: may_leave_static_prefix($parts; $first_glob)}
    end;

def glob_touches_storage($base):
  (if test(glob_chars) then glob_static_prefix else {prefix: ., unbounded: false} end) as $glob
  | if $glob.unbounded then true
    else ($glob.prefix | normalize($base)) as $path | $path == null or ($path | in_storage or is_storage_ancestor)
    end;

def lexer_start:
  {mode: "plain", mode_before_variable: "plain", word: null, word_has_glob: false, word_has_tilde: false,
   tokens: [], nesting: [], paren_depth: 0, context: 0, next_context: 1, chars_to_skip: 0,
   variable_name: "", pending_heredoc_operator: null, pending_heredocs: [], heredoc_line: "", arithmetic_from: null};
def append_to_word($text): .word = ((.word // "") + $text);
def start_word: .word = (.word // "");
def emit_token($token): .tokens += [$token + {context: .context}];
def end_word:
  if .word == null then .
  else
    (if .pending_heredoc_operator != null then
       .pending_heredocs += [{delimiter: .word, strip_tabs: (.pending_heredoc_operator == "<<-")}]
       | .pending_heredoc_operator = null
     else . end)
    | emit_token({kind: "word", text: .word, glob: .word_has_glob, tilde: .word_has_tilde})
    | .word = null | .word_has_glob = false | .word_has_tilde = false
  end;
def emit_operator($operator): end_word | emit_token({kind: "operator", operator: $operator});
def emit_redirect($operator; $fd):
  emit_token({kind: "redirect", operator: $operator, fd: $fd})
  | if $operator == "<<" or $operator == "<<-" then .pending_heredoc_operator = $operator else . end;
def redirect_after_word($operator):
  if (.word // "" | test("^[0-9]+$")) and .word_has_glob == false then
    .word as $fd | .word = null | emit_redirect($operator; $fd)
  else end_word | emit_redirect($operator; "") end;
def open_nested($kind):
  .nesting += [{mode: .mode, word: .word, word_has_glob: .word_has_glob, word_has_tilde: .word_has_tilde,
                paren_depth: .paren_depth, arithmetic_from: .arithmetic_from, context: .context, kind: $kind}]
  | .mode = "plain" | .word = null | .word_has_glob = false | .word_has_tilde = false | .paren_depth = 0
  | .arithmetic_from = null
  | .context = .next_context | .next_context += 1;
def close_nested:
  end_word | .nesting[-1] as $outer
  | .mode = $outer.mode | .word = (($outer.word // "") + unknown_mark)
  | .word_has_glob = $outer.word_has_glob | .word_has_tilde = $outer.word_has_tilde
  | .paren_depth = $outer.paren_depth | .arithmetic_from = $outer.arithmetic_from | .context = $outer.context
  | .nesting = .nesting[:-1];
def in_backquote: (.nesting | length) > 0 and .nesting[-1].kind == "backquote";
def toggle_backquote: if in_backquote then close_nested else open_nested("backquote") end;
def end_variable:
  append_to_word(variable_start + .variable_name + variable_end) | .mode = .mode_before_variable | .variable_name = "";
def end_braced_variable:
  (if (.variable_name | is_identifier) then append_to_word(variable_start + .variable_name + variable_end)
   else append_to_word(unknown_mark) end)
  | .mode = .mode_before_variable | .variable_name = "";
def after_dollar($next; $after_next):
  if $next == "(" then open_nested("paren") | (if $after_next == "(" then .arithmetic_from = 0 else . end) | .chars_to_skip = 1
  elif $next == "{" then start_word | .mode_before_variable = .mode | .mode = "braced_variable" | .variable_name = "" | .chars_to_skip = 1
  elif $next == "\u0027" and .mode == "plain" then start_word | .mode = "ansi_c_quote" | .chars_to_skip = 1
  elif $next == "\"" and .mode == "plain" then start_word | .mode = "double_quote" | .chars_to_skip = 1
  elif $next != null and ($next | test("^[A-Za-z_]$")) then start_word | .mode_before_variable = .mode | .mode = "variable" | .variable_name = ""
  elif $next != null and ($next | test("^[?$#@*!0-9-]$")) then append_to_word(unknown_mark) | .chars_to_skip = 1
  else append_to_word("$") end;

def end_heredoc_line:
  .pending_heredocs[0] as $heredoc
  | (if $heredoc.strip_tabs then (.heredoc_line | sub("^\t+"; "")) else .heredoc_line end) as $line
  | (if $line == $heredoc.delimiter then .pending_heredocs = .pending_heredocs[1:] else . end)
  | .heredoc_line = ""
  | if (.pending_heredocs | length) == 0 then .mode = "plain" else . end;
def close_paren:
  emit_operator(")") | .paren_depth -= 1
  | if .arithmetic_from != null and .paren_depth <= .arithmetic_from then .arithmetic_from = null else . end;

def lex_char($c; $next; $after_next):
  if .mode == "variable" then
    if ($c | test("^[A-Za-z0-9_]$")) then .variable_name += $c else end_variable | lex_char($c; $next; $after_next) end
  elif .mode == "braced_variable" then
    if $c == "}" then end_braced_variable else .variable_name += $c end
  elif .mode == "comment" then
    if $c == "\n" then .mode = "plain" | lex_char($c; $next; $after_next) else . end
  elif .mode == "heredoc_body" then
    if $c == "\n" then end_heredoc_line else .heredoc_line += $c end
  elif .mode == "single_quote" then
    if $c == "\u0027" then .mode = "plain" else append_to_word($c) end
  elif .mode == "ansi_c_quote" then
    if $c == "\\" then append_to_word($next // "") | .chars_to_skip = 1
    elif $c == "\u0027" then .mode = "plain"
    else append_to_word($c) end
  elif .mode == "double_quote" then
    if $c == "\\" then
      if $next == "\n" then .chars_to_skip = 1
      elif $next == "$" or $next == "`" or $next == "\"" or $next == "\\" then append_to_word($next) | .chars_to_skip = 1
      else append_to_word("\\") end
    elif $c == "\"" then .mode = "plain"
    elif $c == "$" then after_dollar($next; $after_next)
    elif $c == "`" then toggle_backquote
    else append_to_word($c) end
  else
    if $c == "\\" then
      if $next == "\n" then .chars_to_skip = 1
      elif $next == null then append_to_word("\\")
      else append_to_word($next) | .chars_to_skip = 1 end
    elif $c == "\u0027" then start_word | .mode = "single_quote"
    elif $c == "\"" then start_word | .mode = "double_quote"
    elif $c == "$" then after_dollar($next; $after_next)
    elif $c == "`" then toggle_backquote
    elif $c == " " or $c == "\t" then end_word
    elif $c == "\n" then
      emit_operator("newline")
      | if (.pending_heredocs | length) > 0 then .mode = "heredoc_body" | .heredoc_line = "" else . end
    elif $c == "#" and .word == null then .mode = "comment"
    elif $c == ";" then (if $next == ";" then emit_operator(";;") | .chars_to_skip = 1 else emit_operator(";") end)
    elif $c == "&" then
      if $next == "&" then emit_operator("&&") | .chars_to_skip = 1
      elif $next == ">" then
        end_word
        | if $after_next == ">" then emit_redirect("&>>"; "") | .chars_to_skip = 2 else emit_redirect("&>"; "") | .chars_to_skip = 1 end
      else emit_operator("&") end
    elif $c == "|" then
      if $next == "|" then emit_operator("||") | .chars_to_skip = 1
      elif $next == "&" then emit_operator("|&") | .chars_to_skip = 1
      else emit_operator("|") end
    elif $c == "(" then
      (if $next == "(" and .arithmetic_from == null then .arithmetic_from = .paren_depth else . end)
      | emit_operator("(") | .paren_depth += 1
    elif $c == ")" then
      if .paren_depth > 0 then close_paren
      elif (.nesting | length) > 0 and .nesting[-1].kind == "paren" then close_nested
      else emit_operator(")") end
    elif ($c == "<" or $c == ">") and .arithmetic_from != null then end_word
    elif $c == ">" then
      if $next == "(" then open_nested("paren") | .chars_to_skip = 1
      elif $next == ">" then redirect_after_word(">>") | .chars_to_skip = 1
      elif $next == "|" then redirect_after_word(">|") | .chars_to_skip = 1
      elif $next == "&" then redirect_after_word(">&") | .chars_to_skip = 1
      else redirect_after_word(">") end
    elif $c == "<" then
      if $next == "(" then open_nested("paren") | .chars_to_skip = 1
      elif $next == "<" then
        if $after_next == "<" then redirect_after_word("<<<") | .chars_to_skip = 2
        elif $after_next == "-" then redirect_after_word("<<-") | .chars_to_skip = 2
        else redirect_after_word("<<") | .chars_to_skip = 1 end
      elif $next == "&" then redirect_after_word("<&") | .chars_to_skip = 1
      elif $next == ">" then redirect_after_word("<>") | .chars_to_skip = 1
      else redirect_after_word("<") end
    elif $c == "*" or $c == "?" or $c == "[" or $c == "{" then .word_has_glob = true | append_to_word($c)
    elif $c == "~" and .word == null then .word_has_tilde = true | append_to_word($c)
    else append_to_word($c) end
  end;

def tokenize:
  [explode[] | [.] | implode] as $chars
  | ($chars | length) as $n
  | [foreach range(0; $n + 1) as $i (lexer_start;
      .tokens = []
      | if $i == $n then
          (if .mode == "variable" then end_variable elif .mode == "heredoc_body" then end_heredoc_line else . end)
          | end_word
          | ((.mode | IN("single_quote", "double_quote", "ansi_c_quote", "braced_variable")) or (.nesting | length) > 0
             or (.pending_heredocs | length) > 0) as $unterminated
          | .tokens += [{context: -1, kind: "end", malformed: $unterminated}]
        elif .chars_to_skip > 0 then .chars_to_skip -= 1
        else lex_char($chars[$i]; $chars[$i + 1]; $chars[$i + 2]) end;
      .tokens[])]
  | {malformed: any(.[]; .kind == "end" and .malformed),
     top_level: [.[] | select(.context == 0)],
     nested: ([.[] | select(.context > 0)] | group_by(.context))};

def split_commands:
  foreach (.[], {kind: "operator", operator: "end"}) as $token ({current: {words: [], redirects: []}, pending_redirect: null, completed: null};
    .completed = null
    | if $token.kind == "word" then
        if .pending_redirect != null then .current.redirects += [.pending_redirect + {target: $token}] | .pending_redirect = null
        else .current.words += [$token] end
      elif $token.kind == "redirect" then
        (if .pending_redirect != null then .current.redirects += [.pending_redirect + {target: null}] else . end)
        | .pending_redirect = {operator: $token.operator, fd: $token.fd}
      else
        (if .pending_redirect != null then .current.redirects += [.pending_redirect + {target: null}] | .pending_redirect = null else . end)
        | .completed = .current
        | .current = {words: [], redirects: []}
      end;
    .completed // empty);

def max_expanded_length: 4096;
def max_reanalyzed_length: 4096;
def variable_value($name; $vars; $cwd):
  if $name == "PWD" then ($cwd // unknown_mark)
  elif $name == "IFS" then unknown_mark
  elif ($vars | has($name)) then $vars[$name]
  else ($ENV[$name] // unknown_mark) end;
def expand_variables($vars; $cwd):
  split(variable_start) as $pieces
  | reduce $pieces[1:][] as $piece ($pieces[0] // "";
      if length > max_expanded_length then .
      else ($piece | split(variable_end)) as [$name, $rest]
        | . + variable_value($name; $vars; $cwd) + $rest
      end)
  | if ($pieces | length) > 1 and length > max_expanded_length then unknown_mark else . end;

def expand($vars; $cwd):
  .tilde as $tilde | .glob as $glob
  | (.text | expand_variables($vars; $cwd)) as $expanded
  | (if $tilde and ($expanded == "~" or ($expanded | startswith("~/"))) then
       (($ENV.HOME // unknown_mark) + ($expanded | ltrimstr("~")))
     else $expanded end) as $value
  | {text: .text, value: ($value | split(unknown_mark) | join("")), unknown: ($value | contains(unknown_mark)), glob: $glob};

def is_standard_stream: test("^/dev/(stdin|stdout|stderr|tty|console|fd/|pts/)|^/proc/(.*/)?fd/");
def writes_to_standard_stream($cwd):
  .unknown or (.value | normalize($cwd) | . == null or is_standard_stream);
def stdout_goes_to_file($redirects; $cwd):
  reduce $redirects[] as $r ("terminal";
    if ($r.operator | IN(">", ">>", ">|")) and ($r.fd | IN("", "1")) or ($r.operator | IN("&>", "&>>")) then
      (if $r.target | writes_to_standard_stream($cwd) then "terminal" else "file" end)
    elif $r.operator == ">&" and ($r.fd | IN("", "1")) then
      (if $r.target.value == "1" then .
       elif $r.target.value == "-" then "file"
       elif ($r.target.value | test("^[0-9]+$")) or ($r.target | writes_to_standard_stream($cwd)) then "terminal"
       else "file" end)
    else . end) == "file";

def readers: ["cat", "tac", "nl", "head", "tail", "sed", "gsed", "awk", "gawk", "mawk", "nawk",
  "grep", "egrep", "fgrep", "zgrep", "rg", "ag", "ack", "jq", "gojq", "yq", "less", "more", "most",
  "od", "xxd", "hexdump", "hd", "strings", "base64", "base32", "cut", "sort", "uniq", "paste", "join",
  "diff", "cmp", "comm", "column", "fold", "fmt", "rev", "expand", "unexpand", "pr", "iconv", "dd",
  "bat", "batcat", "view", "zcat", "bzcat", "xzcat"];
def recursive_by_default: ["rg", "ag", "ack"];
def grep_family: ["grep", "egrep", "fgrep", "zgrep"];
def wrappers: ["sudo", "doas", "nohup", "command", "builtin", "exec", "time", "stdbuf", "setsid",
  "xargs", "env", "timeout", "nice", "ionice", "unbuffer"];
def keywords: ["!", "{", "}", "if", "then", "else", "elif", "fi", "do", "done", "while", "until", "time", "esac"];
def shells: ["bash", "sh", "dash", "zsh", "ksh", "mksh"];
def declarers: ["export", "local", "declare", "typeset", "readonly"];
def is_assignment: test("^[A-Za-z_][A-Za-z0-9_]*\\+?=");
def unknown_word: {text: "", value: "", unknown: true, glob: false};
def current_directory_word: {text: ".", value: ".", unknown: false, glob: false};

def assign($word; $vars; $cwd):
  ($word.text | index("=")) as $i
  | ($word.text[:$i]) as $lhs
  | ($lhs | rtrimstr("+")) as $name
  | ({text: $word.text[$i + 1:], tilde: false, glob: false} | expand($vars; $cwd)) as $e
  | $vars + {($name): (if $lhs != $name or $e.unknown then unknown_mark else $e.value end)};

def basename: split("/") | .[-1];
def command_name: if .unknown or (.glob and (.value | IN("[", "[[") | not)) then null else .value | basename end;

def wrapper_value_options:
  {sudo: ["-u", "-g", "-C", "-p", "-r", "-t", "-T", "-U", "--user", "--group", "--close-from", "--host",
          "--prompt", "--role", "--type", "--command-timeout", "--other-user"],
   doas: ["-u", "-C"],
   stdbuf: ["-i", "-o", "-e", "--input", "--output", "--error"],
   timeout: ["-k", "-s", "--kill-after", "--signal"],
   env: ["-u", "--unset"],
   nice: ["-n", "--adjustment"],
   ionice: ["-c", "-n", "-p", "-P", "-u", "--class", "--classdata", "--pid", "--pgid", "--uid"],
   time: ["-f", "-o", "--format", "--output"],
   exec: ["-a"]};
def wrapper_uninterpretable_options:
  {env: ["-C", "-S", "--chdir", "--split-string"], sudo: ["-D", "--chdir"]};

def wrapper_option_kind($wrapper):
  (wrapper_value_options | .[$wrapper] // []) as $value_options
  | (wrapper_uninterpretable_options | .[$wrapper] // []) as $uninterpretable_options
  | if startswith("--") then
      sub("=.*$"; "") as $option
      | if $option | IN($uninterpretable_options[]) then "uninterpretable"
        elif ($option | IN($value_options[])) and (contains("=") | not) then "takes_next_word"
        else "self_contained" end
    else
      (.[1:] | split("")) as $letters
      | first(range(0; $letters | length) as $i
              | ("-" + $letters[$i]) as $option
              | select($option | IN($value_options[], $uninterpretable_options[]))
              | if $option | IN($uninterpretable_options[]) then "uninterpretable"
                elif $i == ($letters | length) - 1 then "takes_next_word"
                else "self_contained" end)
        // "self_contained"
    end;

def strip_wrapper_options($wrapper):
  if length == 0 then {words: [], uninterpretable: false}
  elif (.[0].value | startswith("-")) then
    (if .[0].unknown then "uninterpretable" else .[0].value | wrapper_option_kind($wrapper) end) as $kind
    | if $kind == "uninterpretable" then {words: [], uninterpretable: true}
      elif $kind == "takes_next_word" then .[2:] | strip_wrapper_options($wrapper)
      else .[1:] | strip_wrapper_options($wrapper) end
  elif $wrapper == "env" and (.[0].text | is_assignment) then .[1:] | strip_wrapper_options($wrapper)
  elif ($wrapper | IN("nice", "ionice")) and (.[0].value | test("^[0-9]+$")) then .[1:] | strip_wrapper_options($wrapper)
  else {words: ., uninterpretable: false} end;

def strip_wrappers:
  if length == 0 or .[0].unknown then {words: ., uninterpretable: false}
  else (.[0].value | basename) as $wrapper
    | if ($wrapper | IN(wrappers[])) then
        (.[1:] | strip_wrapper_options($wrapper)) as $stripped
        | if $stripped.uninterpretable then $stripped
          else $stripped.words | (if $wrapper == "timeout" and length > 0 then .[1:] else . end) | strip_wrappers end
      else {words: ., uninterpretable: false} end
  end;

def strip_keywords:
  until(length == 0 or (((.[0].text | IN(keywords[])) or .[0].text == "function") | not);
        if .[0].text == "function" then .[2:] else .[1:] end);
def loop_headers: ["for", "select"];
def input_readers: {read: "REPLY", mapfile: "MAPFILE", readarray: "MAPFILE"};
def mark_unknown($names): reduce $names[] as $name (.; .vars += {($name): unknown_mark});

def positional_args:
  reduce .[] as $arg ({after_end_of_options: false, args: []};
    if .after_end_of_options then .args += [$arg]
    elif ($arg.unknown | not) and $arg.value == "--" then .after_end_of_options = true
    elif $arg.unknown or ($arg.value | startswith("-") | not) then .args += [$arg]
    else . end)
  | .args;
def pattern_given_by_option:
  any(.[]; (.unknown | not) and (.value | test("^-[A-Za-z]*[ef]|^--(regexp|file)(=|$)")));

def reads_storage($command; $args; $inputs; $state):
  ($command == null
   or ($command | IN(recursive_by_default[]))
   or (($command | IN(grep_family[])) and any($args[];
         .value | test("^-[A-Za-z]*[rR]") or IN("--recursive", "--dereference-recursive", "--directories=recurse") or . == "recurse")))
  as $recursive
  | ($args | positional_args) as $positional
  | (if ($command | IN(grep_family[], recursive_by_default[])) and ($args | pattern_given_by_option | not) then $positional[1:]
     else $positional end) as $operands
  | ($operands
     + [$args[] | select(.unknown | not) | select(.value | contains("=")) | .value |= sub("^[^=]*="; "")]
     + $inputs
     + (if $recursive then [current_directory_word] else [] end)) as $candidates
  | any($state.cwds[]; . == null or in_storage)
    or any($candidates[]; . as $word |
         if $word.unknown then true
         else any($state.cwds[]; . as $cwd |
           ($word.value | if test(glob_chars) and $word.glob then glob_static_prefix else {prefix: ., unbounded: false} end) as $glob
           | if $glob.unbounded then true
             else ($glob.prefix | normalize($cwd)) as $path
               | $path == null or ($path | in_storage) or (($recursive or $word.glob) and ($path | is_storage_ancestor))
             end)
         end);

def analyze($command_line; $state; $depth):
  if $depth > 4 or ($command_line | test(lexer_marks)) then $state + {deny: true}
  else
    ($command_line | tokenize) as $lexed
    | if $lexed.malformed then $state + {deny: true}
      else
        reduce (($lexed.top_level | split_commands), ($lexed.nested[] | split_commands)) as $command ($state;
          if .deny then .
          else
            . as $before
            | [$command.words[] | expand($before.vars; $before.cwd)] as $words
            | [$command.redirects[] | . + {target: (if .target == null then unknown_word else (.target | expand($before.vars; $before.cwd)) end)}] as $redirects
            | [$redirects[] | select(.operator | IN("<", "<>")) | .target] as $inputs
            | stdout_goes_to_file($redirects; $before.cwd) as $to_file
            | ($words | strip_keywords) as $words
            | ($words | until(length == 0 or ((.[0].text | is_assignment) | not); .[1:])) as $after_assignments
            | reduce $words[:($words | length) - ($after_assignments | length)][] as $a (.; .vars = assign($a; .vars; $before.cwd))
            | ($after_assignments | strip_wrappers) as $stripped
            | $stripped.words as $words
            | if ($inputs | length) > 0 and ($to_file | not)
                 and any($inputs[]; .unknown or ([.value | normalize($before.cwds[])] | any(. == null or in_storage))) then .deny = true
              elif $stripped.uninterpretable then (if $to_file then . else .deny = true end)
              elif ($words | length) == 0 then .
              else
                ($words[0] | command_name) as $name
                | $words[1:] as $args
                | if $name == "cd" or $name == "pushd" then
                    ([$args[] | select(.value | startswith("-") | not)] | .[0]) as $target
                    | (if $target == null then ($ENV.HOME // null)
                       elif $target.unknown or $target.value == "-" then null
                       else ($target.value | normalize($before.cwd)) end) as $new_cwd
                    | .cwd = $new_cwd | .cwds += [$new_cwd]
                  elif $name == "popd" then .cwd = null | .cwds += [null]
                  elif $name != null and ($name | IN(loop_headers[])) then
                    mark_unknown([$args[:1][] | .text | select(is_identifier)])
                  elif $name != null and (input_readers | has($name)) then
                    mark_unknown([$args[] | .text | select(is_identifier)] + [input_readers | .[$name]])
                  elif $name != null and ($name | IN(declarers[])) then
                    reduce ($args[] | select(.text | is_assignment)) as $a (.; .vars = assign($a; .vars; $before.cwd))
                  elif $name != null and ($name | IN(shells[])) then
                    ([range(0; $args | length) | select($args[.].value | test("^-[A-Za-z]*c[A-Za-z]*$"))] | .[0]) as $i
                    | if $i == null then .
                      elif ($args[$i + 1] == null) or $args[$i + 1].unknown then .deny = true
                      else analyze($args[$i + 1].value; .; $depth + 1) end
                  elif $name == "eval" then
                    ([$args[].value] | join(" ")) as $evaluated
                    | if any($args[]; .unknown) or ($evaluated | length) > max_reanalyzed_length then .deny = true
                      else analyze($evaluated; .; $depth + 1) end
                  elif $name == null or ($name | IN(readers[])) then
                    if ($to_file | not) and reads_storage($name; (if $name == null then $words else $args end); $inputs; $before) then .deny = true else . end
                  else . end
              end
          end)
      end
  end;

. as $in
| if type != "object" then "deny"
  elif (.agent_id | type) == "string" and .agent_id != "" and .agent_type == "issue-label-classifier" then "allow"
  elif (.cwd | type) != "string" or (.cwd | startswith("/") | not) then "deny"
  elif (.tool_input | type) != "object" then "deny"
  elif .tool_name == "Read" then
    if (.tool_input.file_path | type) != "string" then "deny"
    elif (.tool_input.file_path | normalize($in.cwd) | in_storage) then "deny"
    else "allow" end
  elif .tool_name == "Grep" then
    (.tool_input.path // $in.cwd) as $path
    | if ($path | type) != "string" then "deny"
      elif ($path | normalize($in.cwd) | in_storage or is_storage_ancestor) then "deny"
      else "allow" end
  elif .tool_name == "Glob" then
    (.tool_input.path // $in.cwd) as $path
    | if (.tool_input.pattern | type) != "string" or ($path | type) != "string" then "deny"
      elif (.tool_input.pattern | if startswith("/") then . else ($path | normalize($in.cwd)) + "/" + . end | glob_touches_storage("/")) then "deny"
      else "allow" end
  elif (.tool_input.command | type) == "string" then
    if analyze(.tool_input.command; {cwd: $in.cwd, cwds: [$in.cwd], vars: {}, deny: false}; 0).deny then "deny" else "allow" end
  else "deny" end
'

verdict=$(printf '%s' "$input" | jq -r \
  --arg storage_parent "$storage_parent" --arg storage_run_prefix "$storage_run_prefix" --arg storage_leaf "$storage_leaf" \
  "$program" --args ${roots[@]+"${roots[@]}"} 2> /dev/null) || deny
[ "$verdict" = allow ] || deny
exit 0
