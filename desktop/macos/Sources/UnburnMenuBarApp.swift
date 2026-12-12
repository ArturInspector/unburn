import SwiftUI
import AppKit

struct OverviewResponse: Decodable {
    let summary: SummaryData
    let subscriptions: [SubItem]
    let queue: [QueueItem]?
}

struct SummaryData: Decodable {
    let total_monthly_usd: Double
    let total_extracted_usd: Double
    let total_wasted_usd: Double
    let waste_pct: Int
}

struct SubItem: Decodable, Identifiable {
    let id: String
    let name: String
    let provider: String
    let monthly_usd: Double
    let utilization_pct: Int
    let manage_url: String?
}

struct QueueItem: Decodable {
    let id: String
    let status: String
}

@MainActor
final class UnburnModel: ObservableObject {
    @Published var overview: OverviewResponse?
    @Published var isOnline = false

    private let baseURL = URL(string: "http://127.0.0.1:4242")!
    private var timer: Timer?
    private var daemonProcess: Process?

    init() {
        ensureDaemonRunning()
        refresh()
        timer = Timer.scheduledTimer(withTimeInterval: 15, repeats: true) { [weak self] _ in
            Task { @MainActor in self?.refresh() }
        }
    }

    func refresh() {
        let url = baseURL.appendingPathComponent("api/overview")
        Task {
            do {
                let (data, resp) = try await URLSession.shared.data(from: url)
                guard let http = resp as? HTTPURLResponse, http.statusCode == 200 else {
                    self.isOnline = false
                    return
                }
                self.overview = try JSONDecoder().decode(OverviewResponse.self, from: data)
                self.isOnline = true
            } catch {
                self.isOnline = false
            }
        }
    }

    func rescan() {
        var req = URLRequest(url: baseURL.appendingPathComponent("api/discover/rescan"))
        req.httpMethod = "POST"
        Task {
            _ = try? await URLSession.shared.data(for: req)
            self.refresh()
        }
    }

    func openURL(_ raw: String) {
        guard let url = URL(string: raw) else { return }
        NSWorkspace.shared.open(url)
    }

    private func ensureDaemonRunning() {
        var candidates: [String] = []
        if let res = Bundle.main.resourceURL {
            candidates.append(res.appendingPathComponent("unburn").path)
        }
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        candidates.append("\(home)/.local/bin/unburn")
        candidates.append("/usr/local/bin/unburn")
        candidates.append("/opt/homebrew/bin/unburn")

        guard let bin = candidates.first(where: { FileManager.default.isExecutableFile(atPath: $0) }) else { return }
        let proc = Process()
        proc.executableURL = URL(fileURLWithPath: bin)
        proc.arguments = ["start", "--no-open"]
        proc.standardOutput = FileHandle.nullDevice
        proc.standardError = FileHandle.nullDevice
        do {
            try proc.run()
            daemonProcess = proc
        } catch {}
    }

    func shutdown() { daemonProcess?.terminate() }
}

private extension Color {
    static let ubAccent = Color(red: 255/255, green: 106/255, blue: 0/255)
    static let ubBg = Color(red: 5/255, green: 5/255, blue: 5/255)
    static let ubSurface = Color(red: 20/255, green: 20/255, blue: 23/255)
    static let ubBorder = Color(red: 42/255, green: 42/255, blue: 49/255)
    static let ubText = Color(red: 245/255, green: 245/255, blue: 245/255)
    static let ubMuted = Color(red: 138/255, green: 138/255, blue: 148/255)
}

struct UnburnPopoverView: View {
    @ObservedObject var model: UnburnModel

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 7) {
                Image(systemName: "flame.fill")
                    .font(.system(size: 13, weight: .bold))
                    .foregroundColor(.ubAccent)
                Text("UNBURN")
                    .font(.system(size: 13, weight: .bold))
                    .tracking(1.1)
                    .foregroundColor(.ubText)
                Spacer()
                Button(action: { model.rescan() }) {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 11.5, weight: .semibold))
                        .foregroundColor(.ubMuted)
                }
                .buttonStyle(.plain)
            }

            if let ov = model.overview, model.isOnline {
                HStack(spacing: 6) {
                    Text(String(format: "$%.2f", ov.summary.total_extracted_usd))
                        .font(.system(size: 19, weight: .bold))
                        .monospacedDigit()
                        .foregroundColor(.ubText)
                    Text("|")
                        .foregroundColor(.ubMuted)
                    Text("\(ov.summary.waste_pct)% FREE")
                        .font(.system(size: 15, weight: .bold))
                        .monospacedDigit()
                        .foregroundColor(.ubAccent)
                }
                .padding(.bottom, 4)

                Divider().background(Color.ubBorder)

                VStack(spacing: 6) {
                    ForEach(ov.subscriptions.prefix(3)) { sub in
                        let pct = min(100, max(0, sub.utilization_pct))
                        let clean = sub.name.replacingOccurrences(of: #"\s*\(\$\d+\)"#, with: "", options: .regularExpression).uppercased()
                        VStack(spacing: 5) {
                            HStack {
                                Text(clean)
                                    .font(.system(size: 10.5, weight: .bold))
                                    .tracking(0.6)
                                    .foregroundColor(.ubText)
                                    .lineLimit(1)
                                Spacer()
                                Text("\(pct)%")
                                    .font(.system(size: 11, weight: .semibold))
                                    .monospacedDigit()
                                    .foregroundColor(.ubMuted)
                            }
                            GeometryReader { geo in
                                ZStack(alignment: .leading) {
                                    Capsule().fill(Color.ubBorder)
                                    Capsule().fill(Color.ubAccent)
                                        .frame(width: geo.size.width * CGFloat(pct) / 100.0)
                                }
                            }
                            .frame(height: 3.5)
                        }
                        .padding(8)
                        .background(Color.ubSurface)
                        .overlay(RoundedRectangle(cornerRadius: 8).stroke(Color.ubBorder, lineWidth: 1))
                        .cornerRadius(8)
                    }
                }
            } else {
                Text("DAEMON OFFLINE")
                    .font(.system(size: 12, weight: .bold))
                    .foregroundColor(.ubMuted)
            }

            VStack(spacing: 4) {
                MenuActionRow(icon: "arrow.up.right.square", title: "OPEN DASHBOARD ↗", highlight: true) {
                    model.openURL("http://127.0.0.1:4242")
                }
                MenuActionRow(icon: "cylinder.split.1x2", title: "SUBSCRIPTIONS (\(model.overview?.subscriptions.count ?? 0))", highlight: false) {
                    model.openURL("http://127.0.0.1:4242")
                }
                MenuActionRow(icon: "bolt", title: "RESCAN ACCOUNTS", highlight: false) {
                    model.rescan()
                }
                MenuActionRow(icon: "power", title: "QUIT", highlight: false) {
                    model.shutdown()
                    NSApp.terminate(nil)
                }
            }
        }
        .padding(14)
        .frame(width: 262)
        .background(Color.ubBg)
        .onAppear { model.refresh() }
    }
}

struct MenuActionRow: View {
    let icon: String
    let title: String
    let highlight: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 9) {
                Image(systemName: icon)
                    .font(.system(size: 11.5, weight: .semibold))
                    .foregroundColor(highlight ? .ubAccent : .ubMuted)
                    .frame(width: 15)
                Text(title)
                    .font(.system(size: 11, weight: .bold))
                    .tracking(0.7)
                    .foregroundColor(.ubText)
                Spacer()
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 8)
            .background(highlight ? Color.ubAccent.opacity(0.24) : Color.clear)
            .overlay(RoundedRectangle(cornerRadius: 8).stroke(highlight ? Color.ubAccent.opacity(0.35) : Color.clear, lineWidth: 1))
            .cornerRadius(8)
        }
        .buttonStyle(.plain)
    }
}

@main
struct UnburnMenuBarApp: App {
    @StateObject private var model = UnburnModel()

    var body: some Scene {
        MenuBarExtra {
            UnburnPopoverView(model: model)
        } label: {
            Image(systemName: "flame.fill")
                .foregroundStyle(Color(red: 1.0, green: 0.415, blue: 0.0))
        }
        .menuBarExtraStyle(.window)
    }
}
