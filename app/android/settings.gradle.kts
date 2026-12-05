pluginManagement {
    val flutterSdkPath =
        run {
            val properties = java.util.Properties()
            file("local.properties").inputStream().use { properties.load(it) }
            val flutterSdkPath = properties.getProperty("flutter.sdk")
            require(flutterSdkPath != null) { "flutter.sdk not set in local.properties" }
            flutterSdkPath
        }

    includeBuild("$flutterSdkPath/packages/flutter_tools/gradle")

    repositories {
        // LAB BUILD (2026-12-05): local curl-seeded mirror FIRST; JVM
        // HTTPS through the egress proxy resets, so google()/mavenCentral()
        // cannot resolve here. Mirror: /srv/nexus-lab/maven-mirror.
        maven { url = uri("file:///srv/nexus-lab/maven-mirror") }
        google()
        mavenCentral()
        gradlePluginPortal()
    }
}

// LAB BUILD (2026-12-05): AGP/KGP pinned to 8.11.1/2.0.21, the versions this VM
// can build offline from the curl-seeded mirror (Gradle 8.14; JVM networking
// through the egress proxy resets, so 9.3.1/2.4.20 cannot be resolved here).
// Codex's tree pins 9.3.1/2.4.20 for his PC. Build with
// `flutter build apk --debug --android-skip-build-dependency-validation`.
plugins {
    id("dev.flutter.flutter-plugin-loader") version "1.0.0"
    id("com.android.application") version "8.11.1" apply false
    id("org.jetbrains.kotlin.android") version "2.0.21" apply false
}

include(":app")
