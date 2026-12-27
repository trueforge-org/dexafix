import DexaFixKit
import SwiftUI

struct RootView: View {
    let model: AppModel

    var body: some View {
        NavigationStack {
            if model.account == nil {
                ConnectView(model: model)
            } else {
                MainView(model: model)
            }
        }
        .alert("DexaFix", isPresented: Binding(
            get: { model.notice != nil },
            set: { if !$0 { model.notice = nil } }
        )) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(model.notice ?? "")
        }
    }
}

struct ConnectView: View {
    let model: AppModel
    @State private var address = ""

    var body: some View {
        Form {
            Section {
                TextField("dexafix.example.com", text: $address)
                    .keyboardType(.URL)
                    .textContentType(.URL)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .submitLabel(.continue)
                    .onSubmit { connect() }
                    .accessibilityLabel("Server address")
            } header: {
                Text("Your DexaFix server")
            } footer: {
                Text("You sign in on your server's own page. The app writes DexaFix's estimates to Apple Health.")
            }
            Section {
                Button("Continue") { connect() }
                    .disabled(address.isEmpty || model.connecting)
                if model.connecting {
                    ProgressView()
                        .accessibilityLabel("Connecting")
                }
                if let error = model.connectError {
                    Text(error)
                        .foregroundStyle(.red)
                }
            }
        }
        .navigationTitle("Connect")
    }

    private func connect() {
        let text = address
        Task { await model.connect(to: text) }
    }
}

struct MainView: View {
    let model: AppModel

    var body: some View {
        List {
            Section {
                ForEach(HealthType.allCases, id: \.self) { type in
                    Toggle(type.title, isOn: Binding(
                        get: { model.selected.contains(type) },
                        set: { on in Task { await model.setType(type, on: on) } }
                    ))
                }
            } header: {
                Text("Write to Apple Health")
            } footer: {
                Text("One value a day. A corrected estimate replaces the earlier one.")
            }

            Section("Latest estimates") {
                if model.latest.isEmpty {
                    Text("No estimates yet.")
                }
                ForEach(model.latest, id: \.type) { value in
                    LabeledContent(value.type.title) {
                        VStack(alignment: .trailing) {
                            Text(value.text)
                            Text(value.day.description)
                                .font(.caption)
                                .foregroundStyle(.secondary)
                        }
                    }
                    .accessibilityElement(children: .combine)
                }
            }

            Section("Sync") {
                if let lastSync = model.state.lastSync {
                    LabeledContent("Last sync", value: lastSync.formatted(date: .abbreviated, time: .shortened))
                }
                if let status = model.statusText {
                    Text(status)
                }
                Button("Sync now") {
                    Task { await model.syncNow() }
                }
                .disabled(model.syncing > 0)
                if model.syncing > 0 {
                    ProgressView()
                        .accessibilityLabel("Syncing")
                }
            }
        }
        .navigationTitle("DexaFix")
        .toolbar {
            NavigationLink {
                SettingsView(model: model)
            } label: {
                Label("Settings", systemImage: "gearshape")
            }
        }
        .refreshable { await model.syncNow() }
        .confirmationDialog(
            "The server has no estimates",
            isPresented: Binding(
                get: { model.deletionToConfirm != nil },
                set: { if !$0 { model.deletionToConfirm = nil } }
            ),
            titleVisibility: .visible
        ) {
            Button("Remove from Health", role: .destructive) {
                model.deletionToConfirm = nil
                Task { await model.syncNow(confirmEmptyDeletion: true) }
            }
            Button("Keep them", role: .cancel) {}
        } message: {
            Text("\(model.deletionToConfirm ?? 0) samples that DexaFix wrote would be removed from Apple Health.")
        }
    }
}

struct SettingsView: View {
    let model: AppModel
    @State private var confirmRemoval = false
    @State private var confirmSignOut = false

    var body: some View {
        List {
            Section("Account") {
                if let account = model.account {
                    LabeledContent("Server", value: account.server)
                    LabeledContent("User", value: account.user.username)
                }
            }
            Section {
                Button("Remove DexaFix data from Health", role: .destructive) { confirmRemoval = true }
                    .confirmationDialog("Remove from Health?", isPresented: $confirmRemoval, titleVisibility: .visible) {
                        Button("Remove", role: .destructive) {
                            Task { await model.removeSamples() }
                        }
                        Button("Cancel", role: .cancel) {}
                    } message: {
                        Text("This removes every sample DexaFix wrote and switches the syncing off. Data of other apps stays.")
                    }
                Button("Sign out", role: .destructive) { confirmSignOut = true }
                    .confirmationDialog("Sign out?", isPresented: $confirmSignOut, titleVisibility: .visible) {
                        Button("Sign out, keep the Health data") {
                            Task { await model.signOut(removeSamples: false) }
                        }
                        Button("Sign out and remove the Health data", role: .destructive) {
                            Task { await model.signOut(removeSamples: true) }
                        }
                        Button("Cancel", role: .cancel) {}
                    }
            }
            Section("Privacy") {
                Text("""
                The app talks only to the server you entered. It writes to Apple Health and never reads your \
                Health data. Nothing is sent to the developers of DexaFix, and there is no tracking. The sign-in \
                is kept in this phone's Keychain, and the latest estimates in the app's own storage, which is \
                left out of backups.
                """)
            }
            Section("Health information") {
                Text("DexaFix is not a medical device and gives no medical advice. The values are estimates.")
            }
        }
        .navigationTitle("Settings")
    }
}
