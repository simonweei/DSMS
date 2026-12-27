plugins {
    id("com.android.application") version "9.3.1"

}

android {
    namespace = "local.signage"
    compileSdk = 37
    defaultConfig {
        applicationId = "local.signage"
        minSdk = 26
        targetSdk = 35
        versionCode = 7
        versionName = "0.7"
    }
}

dependencies {
    implementation("androidx.media3:media3-exoplayer:1.5.1")
    implementation("androidx.media3:media3-ui:1.5.1")
}








