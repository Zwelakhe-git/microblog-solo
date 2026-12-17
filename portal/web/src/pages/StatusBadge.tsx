export default function StatusBadge({ health, sync }: { health: string | null; sync: string | null }) {
  if (!health) return <span className="badge gray">Not in Argo CD yet</span>
  const color =
    health === 'Healthy' ? 'green' : health === 'Progressing' ? 'amber' : health === 'Degraded' || health === 'Missing' ? 'red' : 'gray'
  return (
    <span className={`badge ${color}`} title={sync ? `Sync: ${sync}` : undefined}>
      {health}
      {sync && sync !== 'Synced' ? ` · ${sync}` : ''}
    </span>
  )
}
