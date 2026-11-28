// Wear OS: what a watch app has of Wear's libraries (the Asuka CLI's
// asukaModules, in a Wear OS build alone: asuka build --platform wearos).
// Its lists' layout (androidx.wear's WearableLinearLayoutManager), ambient
// mode (AmbientLifecycleObserver), the widgets' complications (a
// ComplicationDataSourceService for each kind) and tiles (TileService,
// ProtoLayout's Material 3). The host finds AsukaWearModule by name.
plugins {
    id("com.android.library")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "dev.asuka.wear"
    compileSdk = 36
    defaultConfig {
        // Wear OS 3, the first Google Play takes new watch apps for.
        minSdk = 30
        consumerProguardFiles("consumer-rules.pro")
    }
    compileOptions {
        isCoreLibraryDesugaringEnabled = true
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    testOptions.unitTests.isReturnDefaultValues = true
    testOptions.unitTests.isIncludeAndroidResources = true
}

kotlin { jvmToolchain(17) }

dependencies {
    coreLibraryDesugaring("com.android.tools:desugar_jdk_libs:2.1.5")
    implementation(project(":asuka"))
    implementation("androidx.recyclerview:recyclerview:1.4.0")
    implementation("androidx.wear:wear:1.4.0")
    // The app's generated services (AsukaComplication_<kind>,
    // AsukaTile_<kind>) subclass this module's, theirs: the app sees them.
    api("androidx.wear.watchface:watchface-complications-data-source-ktx:1.3.0")
    api("androidx.wear.tiles:tiles:1.6.2")
    implementation("androidx.wear.protolayout:protolayout:1.4.2")
    implementation("androidx.wear.protolayout:protolayout-material3:1.4.2")
    implementation("androidx.concurrent:concurrent-futures:1.3.0")
    testImplementation("junit:junit:4.13.2")
    testImplementation("org.json:json:20240303")
    testImplementation("androidx.test:core:1.6.1")
    testImplementation("org.robolectric:robolectric:4.14")
}
