#!/bin/bash
# Alma Watchdog - ensures Alma stays alive
# Usage: nohup ./scripts/watchdog.sh &

ALMA_DIR="/Users/me/Projects/alma"
LOG="/tmp/alma-dev.log"
WATCHDOG_LOG="/tmp/alma-watchdog.log"
CHECK_INTERVAL=10  # seconds

log() {
    echo "[$(date '+%Y-%m-%d %H:%M:%S')] $1" >> "$WATCHDOG_LOG"
}

log "Watchdog started"

while true; do
    # Check if Alma's API server is responding
    if ! /usr/sbin/lsof -iTCP:23001 -P >/dev/null 2>&1; then
        log "Alma is DOWN! Restarting..."
        
        # Kill any zombie Electron processes
        pkill -f "Electron.*alma" 2>/dev/null
        sleep 2
        
        # Restart
        cd "$ALMA_DIR"
        npx electron-vite dev > "$LOG" 2>&1 &
        ALMA_PID=$!
        log "Restarted Alma (PID: $ALMA_PID)"
        
        # Wait for it to come up
        sleep 15
        
        if /usr/sbin/lsof -iTCP:23001 -P >/dev/null 2>&1; then
            log "Alma is back UP"
        else
            log "WARNING: Alma failed to start"
        fi
    fi
    
    sleep $CHECK_INTERVAL
done
