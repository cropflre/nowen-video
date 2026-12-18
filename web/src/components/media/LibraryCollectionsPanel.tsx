import BrowseCollectionsPanel from './BrowseCollectionsPanel'

export default function LibraryCollectionsPanel({ libraryId }: { libraryId: string }) {
  return <BrowseCollectionsPanel mode="library" libraryId={libraryId} />
}
