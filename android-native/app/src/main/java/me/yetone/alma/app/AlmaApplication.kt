package me.yetone.alma.app

import android.app.Application
import androidx.lifecycle.DefaultLifecycleObserver
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.ProcessLifecycleOwner
import me.yetone.alma.support.Log
import me.yetone.alma.support.Platform

class AlmaApplication : Application() {
    override fun onCreate() {
        super.onCreate()
        Platform.init(this)
        PushCenter.setup(this)
        Log.app.info("launch · ${Log.deviceLine}")
        // Once per process, not per Activity: MainActivity gets a new
        // onCreate in the same process after Back closes it and the app is
        // opened again, or on a language change, and each one used to add
        // another observer, so one foregrounding ran resume() (a reconnect,
        // an update check) once for every earlier onCreate.
        ProcessLifecycleOwner.get().lifecycle.addObserver(object : DefaultLifecycleObserver {
            override fun onStart(owner: LifecycleOwner) { app.resume(); me.yetone.alma.support.AppUpdate.resume() }
        })
    }

    companion object {
        /** The one AppModel, created on first use on the main thread (like `@State var app` in AlmaApp). */
        val app: AppModel by lazy { AppModel() }
    }
}
