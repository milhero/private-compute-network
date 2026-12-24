import PCNKit
import SwiftUI

/// Every device in the network with its state, load and current job.
struct DevicesSection: View {
    @Environment(NetworkModel.self) private var model
    @Environment(\.texts) private var texts

    var body: some View {
        let devices = model.sortedDevices
        VStack(alignment: .leading, spacing: 0) {
            SectionHeader(title: texts[.devices], detail: devices.isEmpty ? nil : texts.devicesSummary(devices))
            if devices.isEmpty {
                Text(texts[.noDevices])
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
}

private struct DeviceRow: View {
    @Environment(\.texts) private var texts
    let device: Device
    let isThisMac: Bool
    let jobs: [Job]

    var body: some View {
        let state = Sidebar.show(device)
        let until = texts.extensionMark(device, now: .now)
        HStack(spacing: 10) {
            RowIcon(systemName: symbol)
                .opacity(device.online ? 1 : 0.55)

            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(device.name)
                        .font(.system(size: 13, design: .monospaced))
                        .lineLimit(1)
                    if isThisMac {
                        Text(texts[.thisPc])
                            .font(.system(size: 10, weight: .medium))
                            .foregroundStyle(.secondary)
                            .padding(.horizontal, 5)
                            .padding(.vertical, 1)
                            .background(Capsule().fill(.quaternary.opacity(0.7)))
                    }
                }
                HStack(spacing: 6) {
                    // Computing says more than the exception; its time stands beside it either way.
                    StateMark(until != nil && state != .computing ? .special : Mark(state))
                    Text(texts.deviceStatus(device, jobs: jobs, now: .now))
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                    if let until {
                        Text(until)
                            .font(.system(size: 11))
                            .foregroundStyle(Palette.attention)
                            .lineLimit(1)
                            .fixedSize()
                            .help(texts.extensionNote(device, now: .now) ?? "")
                    }
                }
            }

            Spacer(minLength: 8)

            if device.online {
                VStack(alignment: .trailing, spacing: 4) {
                    Text(texts.loadLabel(device.load))
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                        .monospacedDigit()
                    LoadBar(
                        fraction: device.load.busiest.percent / 100,
                        color: state == .computing ? Palette.accent : Palette.secondaryText
                    )
                }
                .help(texts.loadDetail(device.load))
                .accessibilityLabel(Text(texts.loadLabel(device.load)))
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
}
