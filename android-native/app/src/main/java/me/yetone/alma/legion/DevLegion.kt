// A battle for screenshot runs (debug only): ALMA_DEV_LEGION=1 has the
// offline herdr fixture (DevHerdrSurface) answer /api/legion/op with it;
// ALMA_DEV_LEGION=sheet opens its battle sheet as well.

package me.yetone.alma.legion

object DevLegion {
    val json = """
    {
      "op": {
        "id": "op-dev", "squadId": "sq-dev", "task": "Move payments onto the new ledger, with tests", "lead": "herdr:p3",
        "state": "active", "phase": "battle", "round": 2, "cost": 1.24,
        "rounds": [
          {"title": "Groundwork", "tasks": [{"callsign": "iron-wolf", "what": "Ledger schema and migration", "area": "server/ledger"}]},
          {"title": "Payments", "tasks": [{"callsign": "grey-heron", "what": "Payments onto the ledger", "area": "server/payments"}, {"callsign": "quiet-fox", "what": "Review the move"}]}
        ],
        "members": [
          {"callsign": "iron-wolf", "unitId": "u1", "role": "eng", "agent": "claude", "model": "opus", "state": "done", "area": "server/ledger", "segments": [], "cost": 0.52, "ref": "herdr:p4"},
          {"callsign": "grey-heron", "unitId": "u2", "role": "eng", "agent": "codex", "model": "gpt-5.5", "state": "needs_you", "area": "server/payments", "segments": [], "cost": 0.47, "ref": "herdr:p5"},
          {"callsign": "quiet-fox", "unitId": "u3", "role": "rev", "agent": "claude", "model": "sonnet", "state": "working", "segments": [], "cost": 0.25, "ref": "herdr:p6"}
        ],
        "asks": [
          {"id": "a1", "from": "grey-heron", "text": "Refunds still read the old table. Move them in this round too?", "options": ["Yes", "Next round"], "at": 1765190000000}
        ],
        "board": {"regions": [
          {"dir": "server/ledger", "kind": "dir", "churn": 4, "cells": [{"q":0,"r":0},{"q":1,"r":0},{"q":0,"r":1},{"q":1,"r":-1}], "scouted": true, "owner": "iron-wolf", "state": "taken", "progress": 1},
          {"dir": "server/payments", "kind": "dir", "churn": 6, "cells": [{"q":2,"r":0},{"q":2,"r":-1},{"q":3,"r":-1},{"q":3,"r":0},{"q":2,"r":1}], "scouted": true, "owner": "grey-heron", "state": "active", "progress": 0.4},
          {"dir": "web/checkout", "kind": "dir", "churn": 2, "cells": [{"q":-1,"r":1},{"q":-1,"r":2},{"q":0,"r":2}], "scouted": true, "state": "idle", "progress": 0},
          {"dir": "docs", "kind": "dir", "churn": 1, "cells": [{"q":-1,"r":0},{"q":-2,"r":1}], "scouted": false, "state": "idle", "progress": 0},
          {"dir": "server/refunds", "kind": "dir", "churn": 3, "cells": [{"q":1,"r":1},{"q":1,"r":2}], "scouted": true, "owner": "quiet-fox", "state": "conflict", "progress": 0.5}
        ]}
      },
      "squad": {"id": "sq-dev", "name": "Payments", "formation": "relay", "cwd": "/Users/dev/pay", "orders": {"budget": 5}},
      "progress": {"iron-wolf": 1, "grey-heron": 0.4, "quiet-fox": 0.15}
    }
    """.trimIndent()
}
