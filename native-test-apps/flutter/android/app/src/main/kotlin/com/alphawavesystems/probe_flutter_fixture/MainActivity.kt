package com.alphawavesystems.probe_flutter_fixture

import android.os.Bundle
import android.view.WindowManager
import io.flutter.embedding.android.FlutterActivity

class MainActivity : FlutterActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // This is a test fixture. A phone that locks its screen takes the app to the background, and the agent then stops answering and
        // stops advertising, so a test or Studio's WiFi search silently loses the device. The flag keeps the screen on while the app is
        // in front and needs no permission. It ends with the activity, so the phone sleeps normally once the app is closed.
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
    }
}
