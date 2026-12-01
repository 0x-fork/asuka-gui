// The shortcuts package's Kotlin for Android: a library module the Asuka
// CLI builds into the apps that import the package (asuka platform generate).
plugins {
    id("com.android.library")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "platform.shortcuts"
}
