#if DEBUG
import SwiftUI

/// The Bots & Rooms list with no pairing (ALMA_DEV_SCREEN=bots): the
/// default bot and one of the user's own, to swipe, long-press and delete.
struct DevBotsSurface: View {
    @AppEnvironment private var app

    var body: some View {
        NavigationStack {
            BotsDirectoryView()
        }
        .onAppear {
            let bots: [JSONValue] = [
                ["id": "alma", "slug": "alma", "name": "Alma", "isDefault": true, "enabled": true],
                ["id": "writer", "slug": "writer", "name": "Writer", "description": "Drafts and edits", "color": "#ec4899", "enabled": true],
            ]
            app.bots.devSeed(bots.compactMap(BotProfile.init))
        }
    }
}
#endif
