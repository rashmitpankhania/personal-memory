import AppIntents
import SwiftUI
import WidgetKit

@main
struct MemoryWidgets: WidgetBundle {
    var body: some Widget {
        SnapControl()
    }
}

struct SnapControl: ControlWidget {
    var body: some ControlWidgetConfiguration {
        StaticControlConfiguration(kind: "com.rashmitpankhania.personalmemory.snap") {
            ControlWidgetButton(action: SnapToMemoryIntent()) {
                Label("Snap to Memory", systemImage: "camera")
            }
        }
        .displayName("Snap to Memory")
        .description("Open the camera and save a photo to your memory.")
    }
}
