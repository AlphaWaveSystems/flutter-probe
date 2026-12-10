allprojects {
    repositories {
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
// Forces every plugin subproject to compileSdk 36, the app's compileSdk on
// Flutter 3.50.2, so the plugins compile against the same platform as the app.
// Must be registered
// before evaluationDependsOn(":app") below, which eagerly evaluates :app's
// project dependencies (including this plugin) as part of forcing :app's
// own evaluation order — afterEvaluate can't attach to an already-evaluated
// project. bonsoir_android 7.x reads NsdServiceInfo.hostname, which is in the API 36
// platform (not 35), and the plugin itself declares compileSdk 36.
subprojects {
    afterEvaluate {
        extensions.findByName("android")?.let { ext ->
            (ext as com.android.build.gradle.BaseExtension).compileSdkVersion(36)
        }
    }
}

subprojects {
    project.evaluationDependsOn(":app")
}

tasks.register<Delete>("clean") {
    delete(rootProject.layout.buildDirectory)
}
