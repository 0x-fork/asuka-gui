// The websocket package's Kotlin for Android: a library module the Asuka
// CLI builds into the apps that import the package (asuka platform generate). Its
// Kotlin is in the package's namespace; its dependencies go here.
plugins {
    id("com.android.library")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "platform.websocket"
}

dependencies {
    // HttpURLConnection has no WebSocket: OkHttp's (the client Android's
    // own HttpURLConnection is built from).
    implementation("com.squareup.okhttp3:okhttp:5.4.0")
}
