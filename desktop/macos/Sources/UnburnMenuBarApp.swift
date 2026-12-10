import SwiftUI
import AppKit

// MARK: - API Models

struct OverviewResponse: Decodable {
    let summary: SummaryData
    let subscriptions: [SubItem]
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
    let days_until_renewal: Int
    let manage_url: String?
    let auto_detected: Bool?
}

// MARK: - Store

@MainActor
final class UnburnModel: ObservableObject {
    @Published var overview: OverviewResponse?
    @Published var isOnline = false
    @Published var isSyncing = false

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
                let decoded = try JSONDecoder().decode(OverviewResponse.self, from: data)
                self.overview = decoded
                self.isOnline = true
            } catch {
                self.isOnline = false
            }
        }
    }

    func rescan() {
        isSyncing = true
        var req = URLRequest(url: baseURL.appendingPathComponent("api/discover/rescan"))
        req.httpMethod = "POST"
        Task {
            defer { self.isSyncing = false }
            _ = try? await URLSession.shared.data(for: req)
            self.refresh()
        }
    }

    func openURL(_ raw: String) {
        guard let url = URL(string: raw) else { return }
        NSWorkspace.shared.open(url)
    }

    /// Starts the bundled local Go daemon if not already listening on 127.0.0.1:4242.
    private func ensureDaemonRunning() {
        var candidates: [String] = []
        if let res = Bundle.main.resourceURL {
            candidates.append(res.appendingPathComponent("unburn").path)
        }
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        candidates.append("\(home)/.local/bin/unburn")
        candidates.append("/usr/local/bin/unburn")
        candidates.append("/opt/homebrew/bin/unburn")

        guard let bin = candidates.first(where: { FileManager.default.isExecutableFile(atPath: $0) }) else {
            return
        }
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

    func shutdown() {
        daemonProcess?.terminate()
    }
}

// MARK: - Colors

private extension Color {
    static let ubBg = Color(red: 11/255, green: 11/255, blue: 14/255)
    static let ubSurface = Color(red: 19/255, green: 19/255, blue: 23/255)
    static let ubBorder = Color(red: 35/255, green: 35/255, blue: 41/255)
    static let ubText = Color(red: 244/255, green: 244/255, blue: 245/255)
    static let ubMuted = Color(red: 138/255, green: 138/255, blue: 147/255)
    static let ubGreen = Color(red: 74/255, green: 222/255, blue: 128/255)
    static let ubRed = Color(red: 248/255, green: 113/255, blue: 113/255)
    static let ubRedBar = Color(red: 224/255, green: 82/255, blue: 82/255)
}

// MARK: - Popover View

struct UnburnPopoverView: View {
    @ObservedObject var model: UnburnModel

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            // Header
            HStack(spacing: 8) {
                Image(systemName: "flame.fill")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundColor(.orange)
                Text("Unburn")
                    .font(.system(size: 14, weight: .bold))
                    .foregroundColor(.ubText)
                Spacer()
                Circle()
                    .fill(model.isOnline ? Color.ubGreen : Color.gray)
                    .frame(width: 7, height: 7)
                Button(action: { model.rescan() }) {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 12, weight: .medium))
                        .foregroundColor(.ubMuted)
                }
                .buttonStyle(.plain)
                .help("Rescan local AI tools")

                Button(action: { model.openURL("http://127.0.0.1:4242") }) {
                    Image(systemName: "gearshape")
                        .font(.system(size: 12.5, weight: .medium))
                        .foregroundColor(.ubMuted)
                }
                .buttonStyle(.plain)
                .help("Open full dashboard")
            }

            // Hero stats card
            VStack(alignment: .leading, spacing: 5) {
                if let ov = model.overview, model.isOnline {
                    Text(String(format: "$%.2f", ov.summary.total_extracted_usd))
                        .font(.system(size: 26, weight: .bold, design: .rounded))
                        .monospacedDigit()
                        .foregroundColor(.ubText)
                    HStack(spacing: 4) {
                        Text("Burn (30d)")
                            .foregroundColor(.ubMuted)
                        Text(String(format: "$%.2f", ov.summary.total_wasted_usd))
                            .foregroundColor(.ubText)
                            .fontWeight(.medium)
                        Text("·")
                            .foregroundColor(.ubMuted)
                        Text("\(ov.summary.waste_pct)%")
                            .foregroundColor(.ubRed)
                            .fontWeight(.semibold)
                    }
                    .font(.system(size: 12))
                    .monospacedDigit()
                } else {
                    Text("Daemon offline")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundColor(.ubText)
                    Text("Start local unburn daemon on 127.0.0.1:4242")
                        .font(.system(size: 11.5))
                        .foregroundColor(.ubMuted)
                }
            }
            .padding(13)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Color.ubSurface)
            .overlay(RoundedRectangle(cornerRadius: 11).stroke(Color.ubBorder, lineWidth: 1))
            .cornerRadius(11)

            // Subscriptions
            if let subs = model.overview?.subscriptions, model.isOnline {
                if subs.isEmpty {
                    Text("No AI tools detected yet. Click Rescan or visit an AI app.")
                        .font(.system(size: 12))
                        .foregroundColor(.ubMuted)
                        .padding(.vertical, 6)
                } else {
                    VStack(spacing: 7) {
                        ForEach(subs.prefix(5)) { sub in
                            SubRowCard(sub: sub) {
                                model.openURL(sub.manage_url ?? "http://127.0.0.1:4242")
                            }
                        }
                    }
                }
            }

            // Bottom action
            HStack(spacing: 8) {
                Button(action: { model.openURL("http://127.0.0.1:4242") }) {
                    Text("+ Add")
                        .font(.system(size: 12.5, weight: .medium))
                        .foregroundColor(.ubText)
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 8)
                        .background(Color.ubSurface)
                        .overlay(RoundedRectangle(cornerRadius: 9).stroke(Color.ubBorder, lineWidth: 1))
                        .cornerRadius(9)
                }
                .buttonStyle(.plain)

                Button(action: {
                    model.shutdown()
                    NSApp.terminate(nil)
                }) {
                    Text("Quit")
                        .font(.system(size: 12, weight: .medium))
                        .foregroundColor(.ubMuted)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 8)
                        .background(Color.ubSurface)
                        .overlay(RoundedRectangle(cornerRadius: 9).stroke(Color.ubBorder, lineWidth: 1))
                        .cornerRadius(9)
                }
                .buttonStyle(.plain)
            }
        }
        .padding(14)
        .frame(width: 288)
        .background(Color.ubBg)
        .onAppear { model.refresh() }
    }
}

struct SubRowCard: View {
    let sub: SubItem
    let onTap: () -> Void

    private var cleanName: String {
        sub.name.replacingOccurrences(of: #"\s*\(\$\d+\)"#, with: "", options: .regularExpression)
    }

    private var clampedPct: Int {
        min(100, max(0, sub.utilization_pct))
    }

    private var barColor: Color {
        if clampedPct >= 55 { return .ubGreen }
        if clampedPct > 0 && clampedPct < 35 { return .ubRedBar }
        return Color(white: 0.35)
    }

    private var pctColor: Color {
        if clampedPct >= 55 { return .ubGreen }
        if clampedPct > 0 && clampedPct < 35 { return .ubRed }
        return .ubMuted
    }

    var body: some View {
        Button(action: onTap) {
            VStack(spacing: 7) {
                HStack(spacing: 9) {
                    Text(String(cleanName.prefix(1)).uppercased())
                        .font(.system(size: 11, weight: .bold))
                        .foregroundColor(.ubText)
                        .frame(width: 22, height: 22)
                        .background(Color(red: 28/255, green: 28/255, blue: 34/255))
                        .overlay(RoundedRectangle(cornerRadius: 5).stroke(Color.ubBorder, lineWidth: 1))
                        .cornerRadius(5)

                    Text(cleanName)
                        .font(.system(size: 13, weight: .medium))
                        .foregroundColor(.ubText)
                        .lineLimit(1)
                    Spacer()
                    Text("$\(Int(sub.monthly_usd.rounded()))")
                        .font(.system(size: 12))
                        .monospacedDigit()
                        .foregroundColor(.ubText)
                    Text("\(clampedPct)%")
                        .font(.system(size: 12, weight: .medium))
                        .monospacedDigit()
                        .foregroundColor(pctColor)
                }

                GeometryReader { geo in
                    ZStack(alignment: .leading) {
                        Capsule().fill(Color(red: 35/255, green: 35/255, blue: 42/255))
                        Capsule()
                            .fill(barColor)
                            .frame(width: geo.size.width * CGFloat(clampedPct) / 100.0)
                    }
                }
                .frame(height: 3.5)
            }
            .padding(.horizontal, 11)
            .padding(.vertical, 10)
            .background(Color.ubSurface)
            .overlay(RoundedRectangle(cornerRadius: 10).stroke(Color.ubBorder, lineWidth: 1))
            .cornerRadius(10)
        }
        .buttonStyle(.plain)
    }
}

// MARK: - App Entrypoint

@main
struct UnburnMenuBarApp: App {
    @StateObject private var model = UnburnModel()

    var body: some Scene {
        MenuBarExtra {
            UnburnPopoverView(model: model)
        } label: {
            HStack(spacing: 4) {
                Image(systemName: "flame.fill")
                if let ov = model.overview, model.isOnline {
                    Text("$\(Int(ov.summary.total_extracted_usd.rounded())) · \(ov.summary.waste_pct)%")
                        .monospacedDigit()
                }
            }
        }
        .menuBarExtraStyle(.window)
    }
}
