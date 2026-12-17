import Avi
import SwiftUI

extension EnvironmentValues {
  @Entry var aviCopyText: @MainActor (String) -> Void = { _ in }
}

private nonisolated struct VisualPoint: Decodable, Sendable {
  let label: String
  let display: String
  let fraction: Double
}

private nonisolated struct VisualBlock: Decodable, Sendable {
  let kind: String
  let text: String
  let style: String
  let title: String
  let points: [VisualPoint]?
  let children: [VisualBlock]?
  let markdown: [OpenCodeMarkdownBlock]

  enum CodingKeys: CodingKey {
    case kind, text, style, title, points, children
  }

  init(from decoder: Decoder) throws {
    let fields = try decoder.container(keyedBy: CodingKeys.self)
    kind = try fields.decode(String.self, forKey: .kind)
    text = try fields.decode(String.self, forKey: .text)
    style = try fields.decode(String.self, forKey: .style)
    title = try fields.decode(String.self, forKey: .title)
    points = try fields.decodeIfPresent([VisualPoint].self, forKey: .points)
    children = try fields.decodeIfPresent([VisualBlock].self, forKey: .children)
    markdown = kind == "markdown" ? OpenCodeMarkdownBlock.blocks(from: text) : []
  }
}

struct AviMessageBody: View {
  let text: String
  @State private var blocks: [VisualBlock]?

  var body: some View {
    VStack(alignment: .leading, spacing: 10) {
      if let blocks {
        if blocks.isEmpty {
          Text(verbatim: text).textSelection(.enabled)
        } else {
          VisualStack(blocks: blocks)
        }
      }
    }
    .task(id: text) {
      let result = await Task.detached(priority: .userInitiated) { [text] in
        let json: String = AviVisualize(text)
        return try? JSONDecoder().decode([VisualBlock].self, from: Data(json.utf8))
      }.value
      if !Task.isCancelled { blocks = result ?? [] }
    }
  }
}

private struct VisualStack: View {
  let blocks: [VisualBlock]

  var body: some View {
    VStack(alignment: .leading, spacing: 10) {
      ForEach(blocks.indices, id: \.self) { index in
        let block = blocks[index]
        if block.kind == "markdown" {
          if block.markdown.isEmpty || block.markdown.contains(where: { if case .image = $0.kind { return true }; return false }) {
            Text(verbatim: block.text).textSelection(.enabled)
          } else {
            MarkdownBlocksView(
              blocks: block.markdown,
              server: OpenCodeServer(url: "", username: "", password: ""),
              directory: nil
            )
            .environment(\.imagePreviews, false)
          }
        } else {
          VisualCard(block: block).id(block.kind + block.text)
        }
      }
    }
  }
}

private struct VisualCard: View {
  let block: VisualBlock
  @Environment(\.aviCopyText) private var copyText
  @State private var expanded = false
  @State private var selected = 0
  @State private var copied = false

  private var accent: Color {
    switch block.style {
    case "danger", "P0", "P1": .red
    case "warning", "P2": .orange
    case "success": .green
    default: .accentColor
    }
  }

  var body: some View {
    VStack(alignment: .leading, spacing: 6) {
      if !block.title.isEmpty && block.kind != "aside" {
        Text(verbatim: block.title).font(.headline)
      }
      switch block.kind {
      case "avi-chart":
        VisualChart(points: block.points ?? [], style: block.style)
      case "avi-tabs":
        let tabs = block.children ?? []
        ScrollView(.horizontal, showsIndicators: false) {
          HStack {
            ForEach(tabs.indices, id: \.self) { index in
              Button { selected = index } label: { Text(verbatim: tabs[index].title) }
                .buttonStyle(.bordered)
                .tint(index == selected ? accent : Color.secondary)
                .accessibilityAddTraits(index == selected ? .isSelected : [])
            }
          }
        }
        if !tabs.isEmpty {
          let active = min(selected, tabs.count - 1)
          VisualStack(blocks: tabs[active].children ?? []).id(active)
        }
      case "secret", "aside":
        DisclosureGroup(isExpanded: $expanded) {
          if expanded {
            if block.kind == "secret" {
              Text(verbatim: block.text).textSelection(.enabled)
            } else {
              VisualStack(blocks: block.children ?? [])
            }
          }
        } label: {
          if block.kind == "aside" { Text(verbatim: block.title) }
          else { Text(expanded ? "Hide" : "Show") }
        }
      case "avi-copy":
        Text(verbatim: block.text).font(.body.monospaced()).textSelection(.enabled)
        Button {
          copyText(block.text)
          copied = true
        } label: {
          Label(copied ? "Copied" : "Copy", systemImage: copied ? "checkmark" : "doc.on.doc")
        }
        .buttonStyle(.bordered)
      case "avi-file-mention", "avi-tab":
        VisualStack(blocks: block.children ?? [])
      case "avi-diff":
        ScrollView(.horizontal) {
          VStack(alignment: .leading, spacing: 2) {
            ForEach(Array(block.text.components(separatedBy: "\n").enumerated()), id: \.offset) { _, line in
              let color: Color = switch line.first {
              case "+": .green
              case "-": .red
              case "@": accent
              default: .primary
              }
              Text(verbatim: line).foregroundStyle(color)
            }
          }
          .font(.footnote.monospaced())
          .textSelection(.enabled)
        }
      default:
        if !block.style.isEmpty {
          Text(verbatim: block.style.uppercased()).font(.caption.bold()).foregroundStyle(accent)
        }
        Text(verbatim: block.text).textSelection(.enabled)
      }
    }
    .frame(maxWidth: .infinity, alignment: .leading)
    .padding(12)
    .background(accent.opacity(0.09), in: RoundedRectangle(cornerRadius: 12))
  }
}

private struct VisualChart: View {
  let points: [VisualPoint]
  let style: String

  var body: some View {
    let palette = points.indices.map { index in
      Color(hue: (210 + Double(index) * 137.5).truncatingRemainder(dividingBy: 360) / 360,
            saturation: 0.65, brightness: 0.85)
    }
    if style == "line" || style == "pie" {
      Canvas { context, size in
        if style == "pie" {
          let center = CGPoint(x: size.width / 2, y: size.height / 2)
          var angle = -90.0
          for (index, point) in points.enumerated() {
            let end = angle + point.fraction * 360
            var slice = Path()
            slice.move(to: center)
            slice.addArc(center: center, radius: min(center.x, center.y),
                         startAngle: .degrees(angle), endAngle: .degrees(end), clockwise: false)
            slice.closeSubpath()
            context.fill(slice, with: .color(palette[index]))
            angle = end
          }
        } else {
          var line = Path()
          for (index, point) in points.enumerated() {
            let x = points.count == 1 ? size.width / 2 : size.width * CGFloat(index) / CGFloat(points.count - 1)
            let y = size.height * CGFloat(1 - point.fraction)
            let position = CGPoint(x: x, y: y)
            if index == 0 { line.move(to: position) } else { line.addLine(to: position) }
            let marker = CGRect(x: x - 4, y: y - 4, width: 8, height: 8)
            context.fill(Path(ellipseIn: marker), with: .color(.accentColor))
          }
          context.stroke(line, with: .color(.accentColor), lineWidth: 2)
        }
      }
      .padding(6)
      .frame(height: 144)
      .accessibilityHidden(true)
    }
    ForEach(points.indices, id: \.self) { index in
      let point = points[index]
      HStack {
        if style == "pie" { Circle().fill(palette[index]).frame(width: 10, height: 10) }
        Text(verbatim: point.label)
        Spacer()
        Text(verbatim: point.display).monospacedDigit()
      }
      .accessibilityElement(children: .combine)
      if style == "progress" || style == "bar" {
        GeometryReader { proxy in
          Capsule().fill(Color.accentColor.opacity(0.12))
            .overlay(alignment: .leading) {
              Capsule().fill(Color.accentColor).frame(width: proxy.size.width * CGFloat(point.fraction))
            }
        }
        .frame(height: style == "bar" ? 12 : 6)
      }
    }
  }
}
