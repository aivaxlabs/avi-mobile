import SwiftUI
import UIKit

struct AviTranscript: UIViewRepresentable {
  let messages: [AviChat.Message]

  let copyText: @MainActor (String) -> Void

  func makeCoordinator() -> Coordinator { Coordinator() }

  func makeUIView(context: Context) -> UICollectionView {
    var list = UICollectionLayoutListConfiguration(appearance: .plain)
    list.showsSeparators = false
    let collection = UICollectionView(frame: .zero, collectionViewLayout: UICollectionViewCompositionalLayout.list(using: list))
    collection.keyboardDismissMode = .interactive
    collection.allowsSelection = false
    context.coordinator.install(collection, copyText: copyText)
    return collection
  }

  func updateUIView(_ collection: UICollectionView, context: Context) {
    context.coordinator.update(collection, messages: messages)
  }

  @MainActor final class Coordinator {
    private var dataSource: UICollectionViewDiffableDataSource<Int, String>?
    private var items: [String: AviChat.Message] = [:]
    private var previous: [AviChat.Message] = []

    func install(_ collection: UICollectionView, copyText: @escaping @MainActor (String) -> Void) {
      let registration = UICollectionView.CellRegistration<UICollectionViewListCell, AviChat.Message> { cell, _, message in
        cell.contentConfiguration = UIHostingConfiguration {
          VStack(alignment: .leading, spacing: 6) {
            Text(message.role.capitalized).font(.caption.bold()).foregroundStyle(.secondary)
            if message.role == "assistant" {
              AviMessageBody(text: message.text)
                .environment(\.aviCopyText, copyText)
            } else {
              Text(verbatim: message.text).textSelection(.enabled)
            }
          }
          .frame(maxWidth: .infinity, alignment: .leading)
          .padding(.vertical, 6)
        }
      }
      dataSource = UICollectionViewDiffableDataSource<Int, String>(collectionView: collection) { [weak self] view, path, id in
        view.dequeueConfiguredReusableCell(using: registration, for: path, item: self?.items[id])
      }
    }

    func update(_ collection: UICollectionView, messages: [AviChat.Message]) {
      guard previous != messages else { return }
      let followsTail = previous.isEmpty || collection.contentSize.height + collection.adjustedContentInset.bottom <= collection.bounds.maxY + 48
      previous = messages
      var next: [String: AviChat.Message] = [:]
      var ids: [String] = []
      for message in messages {
        if next.updateValue(message, forKey: message.id) == nil { ids.append(message.id) }
      }
      var snapshot = NSDiffableDataSourceSnapshot<Int, String>()
      snapshot.appendSections([0])
      snapshot.appendItems(ids)
      snapshot.reconfigureItems(ids.filter { items[$0] != nil && items[$0] != next[$0] })
      items = next
      dataSource?.apply(snapshot, animatingDifferences: false) { [weak collection] in
        guard followsTail, let collection else { return }
        let count = collection.numberOfItems(inSection: 0)
        guard count > 0 else { return }
        collection.scrollToItem(at: IndexPath(item: count - 1, section: 0), at: .bottom, animated: false)
      }
    }
  }
}
