#!/bin/bash
paths=(/ /api/sessions /api/servers /static/app.js /api/health /api/snippets /login)
codes=(200 200 200 304 200 201 302)
ms=(12 34 8 2 1 45 19)
echo "listening on :8080"
i=0
while true; do
  n=$((RANDOM % ${#paths[@]}))
  printf '%s  \e[32mGET\e[0m %-16s %s  %sms\n' "$(date +%H:%M:%S)" "${paths[$n]}" "${codes[$n]}" "$((ms[$n] + RANDOM % 9))"
  i=$((i + 1))
  sleep 0.$((3 + RANDOM % 6))
done
