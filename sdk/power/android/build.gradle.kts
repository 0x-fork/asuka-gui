// The power package's Kotlin for Android: a library module the Asuka
// CLI builds into the apps that import the package (asuka platform generate). Its
// Kotlin is in the package's namespace; its dependencies go here.
plugins {
    id("com.android.library")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "platform.power"
}

dependencies {
    implementation("androidx.core:core-ktx:1.16.0")
}
