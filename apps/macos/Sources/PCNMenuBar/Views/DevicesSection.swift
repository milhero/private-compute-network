import PCNKit
import SwiftUI

/// Every device in the network with its state, load and current job.
struct DevicesSection: View {
    @Environment(NetworkModel.self) private var model

    var body: some View {
        let devices = model.sortedDevices
        VStack(alignment: .leading, spacing: 0) {
            SectionHeader(title: "Devices", detail: devices.isEmpty ? nil : onlineSummary(devices))
            if devices.isEmpty {
                Text("No devices to show yet.")
                    .font(.system(size: 12))
                    .foregroundStyle(.secondary)
                    .padding(.horizontal, Metrics.inset)
                    .padding(.vertical, 4)
            }
            ForEach(devices) { device in
                DeviceRow(
                    device: device,
                    isThisMac: device.name == model.thisMac?.device,
                    jobs: device.running.compactMap(model.job(id:))
                )
            }
        }
    }

    private func onlineSummary(_ devices: [Device]) -> String {
        let online = devices.filter(\.online).count
        return String(localized: "\(online) of \(devices.count) online")
    }
}

private struct DeviceRow: View {
    let device: Device
    let isThisMac: Bool
    let jobs: [Job]

    var body: some View {
        let activity = DeviceActivity(device)
        HStack(spacing: 10) {
            RowIcon(systemName: symbol)
                .opacity(device.online ? 1 : 0.55)

            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(device.name)
                        .font(.system(size: 13))
                        .lineLimit(1)
                    if isThisMac {
                        Text("This Mac")
                            .font(.system(size: 10, weight: .medium))
                            .foregroundStyle(.secondary)
                            .padding(.horizontal, 5)
                            .padding(.vertical, 1)
                            .background(Capsule().fill(.quaternary.opacity(0.7)))
                    }
                }
                HStack(spacing: 5) {
                    StateDot(color: Palette.color(for: activity))
                    Text(status(activity))
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
            }

            Spacer(minLength: 8)

            if device.online {
                VStack(alignment: .trailing, spacing: 4) {
                    Text(Format.percent(device.load.cpuPercent))
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                        .monospacedDigit()
                    LoadBar(
                        fraction: device.load.cpuPercent / 100,
                        color: activity == .computing ? Palette.computing : Color.secondary.opacity(0.7)
                    )
                }
                .accessibilityLabel(Text("CPU \(Format.percent(device.load.cpuPercent))"))
            }
        }
        .padding(.horizontal, Metrics.inset)
        .padding(.vertical, 4)
        .accessibilityElement(children: .combine)
    }

    private var symbol: String {
        if device.isVPS { return "server.rack" }
        if device.os == "darwin" { return "laptopcomputer" }
        return "pc"
    }

    private func status(_ activity: DeviceActivity) -> LocalizedStringResource {
        switch activity {
        case .computing:
            guard let job = jobs.first else { return "Computing" }
            let name = "\(job.spec.name) · \(job.spec.project)"
            return device.running.count > 1 ? "\(name) and \(device.running.count - 1) more" : "\(name)"
        case .paused:
            return "Paused"
        case .blocked:
            return "\(Format.reason(device.blocked ?? ""))"
        case .idle:
            return "Ready"
        case .offline:
            guard let seen = device.lastSeen else { return "Offline" }
            return "Offline · last seen \(Format.ago(seen))"
        }
    }
}
