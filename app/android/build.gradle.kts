allprojects {
    repositories {
        // LAB BUILD (2026-12-05): local curl-seeded mirror FIRST; JVM
        // HTTPS through the egress proxy resets, so google()/mavenCentral()
        // cannot resolve here. Mirror: /srv/nexus-lab/maven-mirror.
        maven { url = uri("file:///srv/nexus-lab/maven-mirror") }
        google()
        mavenCentral()
    }
}

val newBuildDir: Directory =
    rootProject.layout.buildDirectory
        .dir("../../build")
        .get()
rootProject.layout.buildDirectory.value(newBuildDir)

subprojects {
    val newSubprojectBuildDir: Directory = newBuildDir.dir(project.name)
    project.layout.buildDirectory.value(newSubprojectBuildDir)
}
subprojects {
    project.evaluationDependsOn(":app")
}

tasks.register<Delete>("clean") {
    delete(rootProject.layout.buildDirectory)
}
