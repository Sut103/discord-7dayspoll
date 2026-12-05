#!/usr/bin/env bash
set -euo pipefail

if [ "$#" -ne 0 ]; then
  echo "usage: $0 < pr.json > payload.json" >&2
  exit 2
fi

jq -c '
  def units: explode | map(if . >= 65536 then 2 else 1 end) | add // 0;

  def truncate($max):
    "…（全文はPRを参照）" as $suffix
    | if units <= $max then .
      else
        ($max - ($suffix | units)) as $budget
        | explode
        | reduce .[] as $c ({units: 0, kept: [], done: false};
            if .done then .
            else
              (if $c >= 65536 then 2 else 1 end) as $w
              | if .units + $w > $budget then .done = true
                else .units += $w | .kept += [$c]
                end
            end)
        | (.kept | implode) + $suffix
      end;

  def section($lines; $name):
    ($lines | map(test("^## " + $name + "[ \\t]*$")) | index(true)) as $start
    | if $start == null then ""
      else
        $lines[$start + 1:]
        | (map(startswith("## ")) | index(true)) as $end
        | (if $end == null then . else .[:$end] end)
        | join("\n")
        | gsub("<!--[\\s\\S]*?-->"; "")
        | gsub("\\A\\s+|\\s+\\z"; "")
      end;

  def has_heading($lines; $name):
    $lines | any(test("^## " + $name + "[ \\t]*$"));

  def fail_missing($names):
    ("error: missing or empty PR body section(s): " + ($names | join(", ")) + "\n") | halt_error(1);

  . as $pr
  | ((.body // "") | gsub("\r\n"; "\n") | gsub("\r"; "\n") | split("\n")) as $lines
  | if has_heading($lines; "お知らせ") then
      section($lines; "お知らせ") as $notice
      | if $notice == "" then fail_missing(["お知らせ"])
        else {
          embeds: [{
            title: (($pr.title // "") | truncate(256)),
            url: $pr.html_url,
            description: ($notice | truncate(4096))
          }],
          allowed_mentions: {parse: []}
        }
        end
    else
      [{name: "目的"}, {name: "ユーザー影響"}]
      | map(. + {value: section($lines; .name)}) as $fields
      | ($fields | map(select(.value == "") | .name)) as $missing
      | if ($missing | length) > 0 then fail_missing($missing)
        else {
          embeds: [{
            title: (($pr.title // "") | truncate(256)),
            url: $pr.html_url,
            fields: ($fields | map(.value |= truncate(1024)))
          }],
          allowed_mentions: {parse: []}
        }
        end
    end
'
