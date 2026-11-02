plugins {
    id("com.android.application") version "8.12.0" apply false
    id("org.jetbrains.kotlin.android") version "2.2.0" apply false
    id("org.jetbrains.kotlin.plugin.compose") version "2.2.0" apply false
    // FCM: reads app/google-services.json (Firebase project alma-1ea26).
    id("com.google.gms.google-services") version "4.4.3" apply false
}
