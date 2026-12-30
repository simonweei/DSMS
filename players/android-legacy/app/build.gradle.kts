plugins {
    id("com.android.application") version "9.3.1"
}

android {
    namespace = "local.signage.legacy"
    compileSdk = 37
    defaultConfig {
        applicationId = "local.signage.legacy"
        minSdk = 19
        targetSdk = 25
        versionCode = 1
        versionName = "0.1"
        testInstrumentationRunner = "local.signage.legacy.PairingTest"
    }
    buildFeatures { buildConfig = true }
    lint {
        // This separate APK is sideloaded on API 19–25 hardware.
        disable += "ExpiredTargetSdkVersion"
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_1_8
        targetCompatibility = JavaVersion.VERSION_1_8
    }
}
