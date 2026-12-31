import { expect, it } from 'vitest'
import { attributeFacts, attributeInput, attributeText, attributeValue, type Attribute } from './attributes'

const one = (data_type: Attribute['data_type'], name = 'x', label = 'X'): Attribute => ({ data_type, name, label, full_name: `custom_attributes.${name}`, custom: true })

it('reads what a form has', () => {
  const read = (type: Attribute['data_type'], ...inputs: string[]) => inputs.map((input) => attributeValue(one(type), input))
  expect(read('integer', ' 12 ', '-3', '1.5', '1e3', '9007199254740993', 'x', ' ')).toEqual([12, -3, undefined, undefined, undefined, undefined, null])
  expect(read('float', '4.5', '-2', '0x10', 'Infinity', '9'.repeat(400), '')).toEqual([4.5, -2, undefined, undefined, undefined, null])
  expect(read('boolean', 'true', 'false', '')).toEqual([true, false, null])
  expect(read('date', '2023-11-14', '1969-12-31', '2023-02-31x', '')).toEqual([1699920000, undefined, undefined, null])
  expect(read('string', ' gold ', '')).toEqual(['gold', null])
})

it('has the same day in a form and in a text', () => {
  expect(attributeInput(one('date'), 1699920000)).toBe('2023-11-14')
  expect(attributeText(one('date'), 1699920000)).toBe('Nov 14, 2023')
  expect([0, false, null, undefined].map((value) => attributeInput(one('string'), value))).toEqual(['0', 'false', '', ''])
})

it('shows labels in the order of the attributes, and what has no attribute by name', () => {
  const values = JSON.parse('{"old":"y","vip":false,"seats":0,"empty":null,"__proto__":"z"}') as Record<string, unknown>
  const facts = attributeFacts([one('integer', 'seats', 'Seats'), one('boolean', 'vip', 'Important'), one('string', 'constructor', 'C')], values)
  expect(facts.map((f) => [f.label, f.value])).toEqual([['Seats', '0'], ['Important', 'No'], ['old', 'y'], ['__proto__', 'z']])
})
