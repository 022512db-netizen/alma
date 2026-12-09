// Catch the Cat: a cat sits in the middle of a board of points; put a stone on
// one each turn and it takes a step along its shortest way to the edge. Fence
// it in and it curls up; let it reach the edge and it's gone. The idea is
// Chat Noir's, credited on the page; the board, the cat and the code are our
// own (iOS: Agents/CatTrap.swift). One page, assets/AgentGames/cat (the same
// folder as iOS's), in a WebView (WebGame.kt); the header shows how many were
// caught and the app keeps the board under way (X: @iamforu_).

package me.yetone.alma.agents

import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier

@Composable
fun CatTrap(onScore: (String) -> Unit, modifier: Modifier = Modifier) = WebGamePage(WebGame.Cat, onScore, modifier)
