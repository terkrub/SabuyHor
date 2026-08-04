// Shared room-search matcher — the same semantics as the ห้องพัก page's
// search box: case-insensitive substring over the row's room number, tenant
// name, phone, and any other searchable fields, joined into one haystack.
// An empty query matches everything.
export function matchesRoomSearch(
  query: string,
  ...fields: Array<string | number | null | undefined>
): boolean {
  const q = query.trim().toLowerCase()
  if (!q) return true
  return fields
    .filter((f) => f !== null && f !== undefined && f !== '')
    .join(' ')
    .toLowerCase()
    .includes(q)
}
