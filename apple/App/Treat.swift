import SwiftUI

/// Gives the dog a treat, after asking: it cannot be taken back.
struct TreatButton: View {
    @Environment(Model.self) private var model
    let camera: Camera
    @State private var asking = false
    @State private var busy = false
    @State private var said: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button { said = nil; asking = true } label: {
                HStack(spacing: 6) { if busy { ProgressView() } else { Text(verbatim: "🍪").accessibilityHidden(true) }; Text(L("treat.button")).fontWeight(.semibold) }
                    .font(.subheadline).padding(.horizontal, 14).frame(minHeight: 44).background(Color.card, in: .capsule)
            }
            .buttonStyle(.plain).disabled(busy)
            if let said { Text(said).font(.footnote).foregroundStyle(Color.quiet) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .alert(L("treat.title"), isPresented: $asking) {
            Button(L("cancel"), role: .cancel) {}
            Button(L("treat.button"), action: give)
        } message: { Text(L("treat.text", camera.name)) }
    }

    /// Sent once and never again by itself: two treats for one press would be worse than none.
    private func give() {
        guard let api = model.api, !busy else { return }
        busy = true
        Task {
            do { try await api.treat(camera.id); said = L("treat.thrown") } catch { said = error.localizedDescription }
            busy = false
        }
    }
}
