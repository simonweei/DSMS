plugins {
    id("com.android.application") version "9.3.1"
}

val terminalVersionCode = providers.environmentVariable("SIGNAGE_TERMINAL_VERSION_CODE")
    .map { it.toInt() }
    .getOrElse(11)
val releaseKeystore = providers.environmentVariable("SIGNAGE_ANDROID_KEYSTORE")

android {
    namespace = "local.signage"
    compileSdk = 37
    defaultConfig {
        applicationId = "local.signage"
        minSdk = 26
        targetSdk = 35
        versionCode = terminalVersionCode
        versionName = "0.$terminalVersionCode"
    }
    if (releaseKeystore.isPresent) {
        val releaseSigning = signingConfigs.create("terminalRelease") {
            storeFile = file(releaseKeystore.get())
            storePassword = providers.environmentVariable("SIGNAGE_ANDROID_STORE_PASSWORD").get()
            keyAlias = providers.environmentVariable("SIGNAGE_ANDROID_KEY_ALIAS").get()
            keyPassword = providers.environmentVariable("SIGNAGE_ANDROID_KEY_PASSWORD").get()
        }
        buildTypes.named("release") {
            signingConfig = releaseSigning
        }
    }
}

dependencies {
    implementation("androidx.media3:media3-exoplayer:1.5.1")
    implementation("androidx.media3:media3-ui:1.5.1")
}








