package me.yetone.alma.threads

import org.junit.Assert.assertEquals
import org.junit.Test

class SideSwitchTest {
    @Test fun aComputerWithoutADesktopHasNoRemoteDesktopTab() {
        assertEquals(
            listOf(SidebarSide.Alma, SidebarSide.Herdr, SidebarSide.Screen),
            switchSides(SidebarSide.Alma, herdr = true, alma = true, desktop = true),
        )
        assertEquals(listOf(SidebarSide.Alma, SidebarSide.Herdr), switchSides(SidebarSide.Alma, herdr = true, alma = true, desktop = false))
        assertEquals(listOf(SidebarSide.Alma), switchSides(SidebarSide.Alma, herdr = false, alma = true, desktop = false))
    }

    /** The side on screen keeps its tab when its setting goes off. */
    @Test fun theSideShownIsAlwaysThere() {
        assertEquals(listOf(SidebarSide.Alma, SidebarSide.Herdr), switchSides(SidebarSide.Alma, herdr = true, alma = false, desktop = false))
        assertEquals(listOf(SidebarSide.Alma, SidebarSide.Herdr), switchSides(SidebarSide.Herdr, herdr = false, alma = true, desktop = false))
    }
}
