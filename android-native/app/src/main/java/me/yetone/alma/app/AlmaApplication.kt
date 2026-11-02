package me.yetone.alma.app

import android.app.Application
import me.yetone.alma.support.Log
import me.yetone.alma.support.Platform

class AlmaApplication : Application() {
    override fun onCreate() {
        super.onCreate()
        Platform.init(this)
        PushCenter.setup(this)
        Log.app.info("launch · ${Log.deviceLine}")
    }

    companion object {
        /** The one AppModel, created on first use on the main thread (like `@State var app` in AlmaApp). */
        val app: AppModel by lazy { AppModel() }
    }
}
