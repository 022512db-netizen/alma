// Chocolate Chips: pick the hard dark chips out of a cookie, gently, or the
// chip snaps; melt what you saved over hot water and pour it into a mould
// (iOS: Agents/CookieChips.swift). The game is one page with its photographs,
// in assets/AgentGames/cookie (the same folder as iOS's), drawn in a WebView
// (WebGame.kt); the sheet's header shows its score and the app keeps its save.

package me.yetone.alma.agents

import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier

@Composable
fun CookieChips(onScore: (String) -> Unit, modifier: Modifier = Modifier) = WebGamePage(WebGame.Cookie, onScore, modifier)
