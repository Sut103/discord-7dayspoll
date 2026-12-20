#!/usr/bin/env bash
set -u

deny() {
  printf '%s\n' 'triage-read-guard: blocked. This session may not read the issue text that triage-issue-labels saves under /tmp/triage-issue-labels.*/untrusted/. Only the issue-label-classifier subagent may read it.' >&2
  exit 2
}

shopt -s nullglob
storage=(/tmp/triage-issue-labels.*/untrusted)
shopt -u nullglob

IFS= read -r -d '' input || :

# Without any storage directory nothing can leak, unless the same command creates one and reads it.
if [ "${#storage[@]}" -eq 0 ] && [[ $input != *triage-issue-labels* ]]; then
  exit 0
fi

command -v jq > /dev/null 2>&1 || deny

roots=()
for d in "${storage[@]}"; do
  roots+=("$d")
  c=$(cd -- "$d" 2> /dev/null && pwd -P) && roots+=("$c")
done

program='
def rule: "^/tmp/triage-issue-labels\\.[^/]+/untrusted(/|$)";
def rule_ancestor: "^/(tmp(/triage-issue-labels\\.[^/]+)?)?$";
def roots: $ARGS.positional;

def norm($base):
  (if startswith("/") then . elif $base == null then null else $base + "/" + . end)
  | if . == null then null else
      split("/")
      | reduce .[] as $c ([]; if $c == "" or $c == "." then . elif $c == ".." then .[:-1] else . + [$c] end)
      | "/" + join("/")
    end;

def within($a; $b): $b == "/" or $a == $b or ($a | startswith($b + "/"));
def inside: . as $p | test(rule) or any(roots[]; within($p; .));
def ancestor: . as $p | test(rule_ancestor) or any(roots[]; within(.; $p));

def globchars: "[*?\\[{]";
def gprefix:
  . as $s | split("/") as $c
  | ([range(0; $c | length) | select($c[.] | test(globchars))] | .[0]) as $i
  | if $i == null then {p: $s, dd: false}
    else {p: ($c[:$i] | join("/") | if . == "" and ($s | startswith("/")) then "/" else . end),
          dd: any($c[$i:][]; . == "..")}
    end;

def path_touches($base):
  (if test(globchars) then gprefix else {p: ., dd: false} end) as $g
  | if $g.dd then true
    else ($g.p | norm($base)) as $p | $p == null or ($p | inside or ancestor)
    end;

def init: {m: "n", pm: "n", cur: null, g: false, td: false, out: [], st: [], dep: 0,
           ctx: 0, nid: 1, skip: 0, vn: "", hdn: null, hds: [], line: ""};
def addc($c): .cur = ((.cur // "") + $c);
def emit($t): .out += [$t + {c: .ctx}];
def endw:
  if .cur == null then .
  else
    (if .hdn != null then .hds += [{d: .cur, t: (.hdn == "<<-")}] | .hdn = null else . end)
    | emit({k: "w", s: .cur, g: .g, td: .td})
    | .cur = null | .g = false | .td = false
  end;
def op($o): endw | emit({k: "o", o: $o});
def redir($o; $fd): emit({k: "r", o: $o, fd: $fd}) | if $o == "<<" or $o == "<<-" then .hdn = $o else . end;
def fdredir($o):
  if (.cur // "" | test("^[0-9]+$")) and .g == false then .cur as $fd | .cur = null | redir($o; $fd)
  else endw | redir($o; "") end;
def push($kind):
  .st += [{m: .m, cur: .cur, g: .g, td: .td, dep: .dep, ctx: .ctx, kind: $kind}]
  | .m = "n" | .cur = null | .g = false | .td = false | .dep = 0 | .ctx = .nid | .nid += 1;
def pop:
  endw | .st[-1] as $f
  | .m = $f.m | .cur = (($f.cur // "") + "\u0003") | .g = $f.g | .td = $f.td | .dep = $f.dep | .ctx = $f.ctx
  | .st = .st[:-1];
def finishvar: addc("\u0001" + .vn + "\u0002") | .m = .pm | .vn = "";
def finishbrace:
  (if (.vn | test("^[A-Za-z_][A-Za-z0-9_]*$")) then addc("\u0001" + .vn + "\u0002") else addc("\u0003") end)
  | .m = .pm | .vn = "";
def dollar($nx; $nx2):
  if $nx == "(" then push("paren") | .skip = 1
  elif $nx == "{" then .cur = (.cur // "") | .pm = .m | .m = "b" | .vn = "" | .skip = 1
  elif $nx == "\u0027" and .m == "n" then .cur = (.cur // "") | .m = "a" | .skip = 1
  elif $nx == "\"" and .m == "n" then .cur = (.cur // "") | .m = "d" | .skip = 1
  elif $nx != null and ($nx | test("^[A-Za-z_]$")) then .cur = (.cur // "") | .pm = .m | .m = "v" | .vn = ""
  elif $nx != null and ($nx | test("^[?$#@*!0-9-]$")) then addc("\u0003") | .skip = 1
  else addc("$") end;
def in_bt: (.st | length) > 0 and .st[-1].kind == "bt";

def ch($c; $nx; $nx2):
  if .m == "v" then
    if ($c | test("^[A-Za-z0-9_]$")) then .vn += $c else finishvar | ch($c; $nx; $nx2) end
  elif .m == "b" then
    if $c == "}" then finishbrace else .vn += $c end
  elif .m == "c" then
    if $c == "\n" then .m = "n" | ch($c; $nx; $nx2) else . end
  elif .m == "h" then
    if $c == "\n" then
      .hds[0] as $h
      | (if $h.t then (.line | sub("^\t+"; "")) else .line end) as $l
      | (if $l == $h.d then .hds = .hds[1:] else . end)
      | .line = ""
      | if (.hds | length) == 0 then .m = "n" else . end
    else .line += $c end
  elif .m == "s" then
    if $c == "\u0027" then .m = "n" else addc($c) end
  elif .m == "a" then
    if $c == "\\" then addc($nx // "") | .skip = 1
    elif $c == "\u0027" then .m = "n"
    else addc($c) end
  elif .m == "d" then
    if $c == "\\" then
      if $nx == "\n" then .skip = 1
      elif $nx == "$" or $nx == "`" or $nx == "\"" or $nx == "\\" then addc($nx) | .skip = 1
      else addc("\\") end
    elif $c == "\"" then .m = "n"
    elif $c == "$" then dollar($nx; $nx2)
    elif $c == "`" then (if in_bt then pop else push("bt") end)
    else addc($c) end
  else
    if $c == "\\" then
      if $nx == "\n" then .skip = 1
      elif $nx == null then addc("\\")
      else addc($nx) | .skip = 1 end
    elif $c == "\u0027" then .cur = (.cur // "") | .m = "s"
    elif $c == "\"" then .cur = (.cur // "") | .m = "d"
    elif $c == "$" then dollar($nx; $nx2)
    elif $c == "`" then (if in_bt then pop else push("bt") end)
    elif $c == " " or $c == "\t" then endw
    elif $c == "\n" then op("nl") | (if (.hds | length) > 0 then .m = "h" | .line = "" else . end)
    elif $c == "#" and .cur == null then .m = "c"
    elif $c == ";" then (if $nx == ";" then op(";;") | .skip = 1 else op(";") end)
    elif $c == "&" then
      if $nx == "&" then op("&&") | .skip = 1
      elif $nx == ">" then endw | (if $nx2 == ">" then redir("&>>"; "") | .skip = 2 else redir("&>"; "") | .skip = 1 end)
      else op("&") end
    elif $c == "|" then
      if $nx == "|" then op("||") | .skip = 1
      elif $nx == "&" then op("|&") | .skip = 1
      else op("|") end
    elif $c == "(" then op("(") | .dep += 1
    elif $c == ")" then
      if .dep > 0 then op(")") | .dep -= 1
      elif (.st | length) > 0 and .st[-1].kind == "paren" then pop
      else op(")") end
    elif $c == ">" then
      if $nx == "(" then push("paren") | .skip = 1
      elif $nx == ">" then fdredir(">>") | .skip = 1
      elif $nx == "|" then fdredir(">|") | .skip = 1
      elif $nx == "&" then fdredir(">&") | .skip = 1
      else fdredir(">") end
    elif $c == "<" then
      if $nx == "(" then push("paren") | .skip = 1
      elif $nx == "<" then
        if $nx2 == "<" then fdredir("<<<") | .skip = 2
        elif $nx2 == "-" then fdredir("<<-") | .skip = 2
        else fdredir("<<") | .skip = 1 end
      elif $nx == "&" then fdredir("<&") | .skip = 1
      elif $nx == ">" then fdredir("<>") | .skip = 1
      else fdredir("<") end
    elif $c == "*" or $c == "?" or $c == "[" or $c == "{" then .g = true | addc($c)
    elif $c == "~" and .cur == null then .td = true | addc($c)
    else addc($c) end
  end;

def tokenize:
  [explode[] | [.] | implode] as $cs
  | ($cs | length) as $n
  | [foreach range(0; $n + 1) as $i (init;
      .out = []
      | if $i == $n then
          (if .m == "v" then finishvar else . end)
          | ((.m | IN("s", "d", "a", "b")) or (.st | length) > 0) as $bad
          | endw
          | .out += [{c: -1, k: "end", bad: $bad}]
        elif .skip > 0 then .skip -= 1
        else ch($cs[$i]; $cs[$i + 1]; $cs[$i + 2]) end;
      .out[])]
  | {bad: any(.[]; .k == "end" and .bad),
     main: [.[] | select(.c == 0)],
     nest: ([.[] | select(.c > 0)] | group_by(.c))};

def commands:
  foreach (.[], {k: "o", o: "end"}) as $t ({cur: {w: [], r: []}, pend: null, done: null};
    .done = null
    | if $t.k == "w" then
        if .pend != null then .cur.r += [.pend + {t: $t}] | .pend = null else .cur.w += [$t] end
      elif $t.k == "r" then
        (if .pend != null then .cur.r += [.pend + {t: null}] else . end) | .pend = {o: $t.o, fd: $t.fd}
      else
        (if .pend != null then .cur.r += [.pend + {t: null}] | .pend = null else . end)
        | .done = (.cur + {pipe: ($t.o == "|" or $t.o == "|&")})
        | .cur = {w: [], r: []}
      end;
    .done // empty);

def expand($vars; $cwd):
  .td as $td | .g as $g
  | (.s | gsub("\u0001(?<n>[^\u0002]*)\u0002";
      (.n as $n | if $n == "PWD" then ($cwd // "\u0003")
                  elif ($vars | has($n)) then $vars[$n]
                  else ($ENV[$n] // "") end))) as $e
  | (if $td and ($e == "~" or ($e | startswith("~/"))) then (($ENV.HOME // "\u0003") + ($e | ltrimstr("~"))) else $e end) as $e2
  | {s: .s, v: ($e2 | gsub("\u0003"; "")), unk: ($e2 | contains("\u0003")), g: $g};

def terminal: test("^/dev/(stdout|stderr|tty|console|fd/|pts/)|^/proc/[^/]+/fd/");
def stdout_to_file($rs):
  reduce $rs[] as $r ("tty";
    if ($r.o | IN(">", ">>", ">|")) and ($r.fd | IN("", "1")) or ($r.o | IN("&>", "&>>")) then
      (if $r.t.unk or ($r.t.v | terminal) then "tty" else "file" end)
    elif $r.o == ">&" and ($r.fd | IN("", "1")) then
      (if $r.t.v == "1" then .
       elif $r.t.v == "-" then "file"
       elif $r.t.unk or ($r.t.v | test("^[0-9]+$")) or ($r.t.v | terminal) then "tty"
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
def assignment: test("^[A-Za-z_][A-Za-z0-9_]*\\+?=");
def unknown_word: {s: "", v: "", unk: true, g: false};

def setvar($w; $vars; $cwd):
  ($w.s | index("=")) as $i
  | ($w.s[:$i]) as $lhs
  | ($lhs | rtrimstr("+")) as $n
  | ({s: $w.s[$i + 1:], td: false, g: false} | expand($vars; $cwd)) as $e
  | $vars + {($n): (if $lhs != $n or $e.unk then "\u0003" else $e.v end)};

def base: split("/") | .[-1];

def unwrap:
  if length == 0 or .[0].unk then .
  else (.[0].v | base) as $n
    | if ($n | IN(wrappers[])) then
        .[1:]
        | until(length == 0 or ((.[0].v | startswith("-")) or (($n == "env") and (.[0].s | assignment)) or (($n | IN("nice", "ionice")) and (.[0].v | test("^[0-9]+$")))) | not; .[1:])
        | (if $n == "timeout" and length > 0 then .[1:] else . end)
        | unwrap
      else . end
  end;

def touching($cmd; $args; $ins; $S):
  ($cmd | IN(recursive_by_default[])) or (($cmd | IN(grep_family[])) and any($args[];
    .v | test("^-[A-Za-z]*[rR]") or IN("--recursive", "--dereference-recursive", "--directories=recurse") or . == "recurse")) as $rec
  | ([$args[] | select(.unk or (.v | startswith("-") | not))]
     + [$args[] | select(.unk | not) | select(.v | contains("=")) | .v |= sub("^[^=]*="; "")]
     + $ins
     + (if $rec then [{s: ".", v: ".", unk: false, g: false}] else [] end)) as $cands
  | any($S.cwds[]; . == null or inside)
    or any($cands[]; . as $w |
         if $w.unk then true
         else any($S.cwds[]; . as $cwd |
           ($w.v | if test(globchars) and $w.g then gprefix else {p: ., dd: false} end) as $gp
           | if $gp.dd then true
             else ($gp.p | norm($cwd)) as $p
               | $p == null or ($p | inside) or (($rec or $w.g) and ($p | ancestor))
             end)
         end);

def analyze($cmd; $S; $depth):
  if $depth > 4 or ($cmd | test("[\u0001-\u0003]")) then $S + {deny: true}
  else
    ($cmd | tokenize) as $t
    | if $t.bad then $S + {deny: true}
      else
        reduce (($t.main | commands), ($t.nest[] | commands)) as $c ($S;
          if .deny then .
          else
            . as $s
            | [$c.w[] | expand($s.vars; $s.cwd)] as $ws
            | [$c.r[] | . + {t: (if .t == null then unknown_word else (.t | expand($s.vars; $s.cwd)) end)}] as $rs
            | [$rs[] | select(.o | IN("<", "<>")) | .t] as $ins
            | stdout_to_file($rs) as $tofile
            | ($ws | until(length == 0 or ((.[0].s | IN(keywords[])) | not); .[1:])) as $ws
            | ($ws | until(length == 0 or ((.[0].s | assignment) | not); .[1:])) as $rest
            | reduce $ws[:($ws | length) - ($rest | length)][] as $a (.; .vars = setvar($a; .vars; $s.cwd))
            | ($rest | unwrap) as $w
            | if ($ins | length) > 0 and ($tofile | not)
                 and any($ins[]; .unk or ([.v | norm($s.cwds[])] | any(. == null or inside))) then .deny = true
              elif ($w | length) == 0 then .
              else
                (if $w[0].unk then null else ($w[0].v | base) end) as $name
                | $w[1:] as $args
                | if $name == "cd" or $name == "pushd" then
                    ([$args[] | select(.v | startswith("-") | not)] | .[0]) as $t
                    | (if $t == null then ($ENV.HOME // null)
                       elif $t.unk or $t.v == "-" then null
                       else ($t.v | norm($s.cwd)) end) as $new
                    | .cwd = $new | .cwds += [$new]
                  elif $name == "popd" then .cwd = null | .cwds += [null]
                  elif $name != null and ($name | IN(declarers[])) then
                    reduce ($args[] | select(.s | assignment)) as $a (.; .vars = setvar($a; .vars; $s.cwd))
                  elif $name != null and ($name | IN(shells[])) then
                    ([range(0; $args | length) | select($args[.].v | test("^-[A-Za-z]*c[A-Za-z]*$"))] | .[0]) as $i
                    | if $i == null then .
                      elif ($args[$i + 1] == null) or $args[$i + 1].unk then .deny = true
                      else analyze($args[$i + 1].v; .; $depth + 1) end
                  elif $name == "eval" then
                    if any($args[]; .unk) then .deny = true
                    else analyze([$args[].v] | join(" "); .; $depth + 1) end
                  elif $name == null or ($name | IN(readers[])) then
                    if ($tofile | not) and touching($name // ""; $args; $ins; $s) then .deny = true else . end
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
    elif (.tool_input.file_path | norm($in.cwd) | inside) then "deny"
    else "allow" end
  elif .tool_name == "Grep" then
    (.tool_input.path // $in.cwd) as $p
    | if ($p | type) != "string" then "deny"
      elif ($p | norm($in.cwd) | inside or ancestor) then "deny"
      else "allow" end
  elif .tool_name == "Glob" then
    (.tool_input.path // $in.cwd) as $p
    | if (.tool_input.pattern | type) != "string" or ($p | type) != "string" then "deny"
      elif (.tool_input.pattern | if startswith("/") then . else ($p | norm($in.cwd)) + "/" + . end | path_touches("/")) then "deny"
      else "allow" end
  elif (.tool_input.command | type) == "string" then
    if analyze(.tool_input.command; {cwd: $in.cwd, cwds: [$in.cwd], vars: {}, deny: false}; 0).deny then "deny" else "allow" end
  else "deny" end
'

verdict=$(printf '%s' "$input" | jq -r "$program" --args ${roots[@]+"${roots[@]}"} 2> /dev/null) || deny
[ "$verdict" = allow ] || deny
exit 0
