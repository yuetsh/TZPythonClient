export function scoreText(v: any): string {
  if (v === null || v === undefined) return '-'
  const n = Number(v)
  if (isNaN(n)) return '-'
  return String(Math.round(n * 100) / 100)
}
