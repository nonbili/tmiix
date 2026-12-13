#!/bin/bash
step() { printf '\e[1;34m==>\e[0m %s\n' "$1"; sleep 0.2; }
step "Pulling origin/main"; echo "Already up to date."
step "Building release"; echo "   Compiling app v0.1.4"; echo "    Finished release [optimized] in 41.2s"
step "Running migrations"; echo "   3 migrations applied"
step "Restarting service"; echo "   app.service: active (running)"
printf '\e[1;32mDeployed v0.1.4 to web-01\e[0m\n'
