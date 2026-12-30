/** What can stand in a saved reply. The server has the same list. */
export const fields = ['user.name', 'user.first_name', 'user.email', 'user.phone', 'company.name', 'teammate.name', 'teammate.first_name'] as const
export type Field = (typeof fields)[number]

/** Those about the teammate always have a value. */
export const canBeEmpty = (field: Field) => !field.startsWith('teammate.')

/** A field as it stands in the text. What would end the fallback early is left out. */
export function placeholder(field: Field, fallback: string) {
  const text = fallback.replace(/"/g, '\'').replace(/[{}]/g, '').trim()
  return text && canBeEmpty(field) ? `{{${field}|fallback:"${text}"}}` : `{{${field}}}`
}
