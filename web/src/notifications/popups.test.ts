import { describe, expect, it } from 'vitest'
import { fresh } from './popups'
import { noticeLink, noticeText, type Notice } from './text'

const notice = (more: Partial<Notice>): Notice => ({ id: '1', kind: 'message', conversation: '7', customer: 'Rosa', by: null, count: 1, at: 1, read: false, alert: true, ...more })

describe('notifications', () => {
  it('are new if they are not known, or happened again', () => {
    const all = [notice({}), notice({ id: '2', count: 3 }), notice({ id: '3' })]
    expect(fresh(all, { 2: 2, 3: 1 }).map((n) => n.id)).toEqual(['1', '2'])
  })
  it('stay in the list if that was the choice', () => {
    expect(fresh([notice({ alert: false })], {})).toEqual([])
  })
  it('say who and what', () => {
    expect(noticeText(notice({}))).toBe('Rosa wrote to you')
    expect(noticeText(notice({ count: 10 }))).toBe('Rosa wrote to you 10 times')
    expect(noticeText(notice({ kind: 'assignment', by: 'Mei' }))).toBe('Mei gave you the conversation with Rosa')
    expect(noticeText(notice({ kind: 'assignment' }))).toBe('You got the conversation with Rosa')
    expect(noticeText(notice({ customer: null, kind: 'unassigned' }))).toContain('nobody has the conversation')
  })
})

it('opens Team on Widget for a flood in the list or a pop-up', () => {
  const flood = notice({ id: '2', kind: 'flood', conversation: null, customer: null, count: 73 })
  expect(fresh([notice({}), flood], {})).toEqual([notice({}), flood])
  expect(noticeText(flood)).toBe('Unusually many new chats from the widget: 73 in the last hour')
  expect(noticeLink(flood)).toEqual({ path: '/team', query: { tab: 'widget' } })
  expect(noticeLink(notice({}))).toEqual({ path: '/inbox', query: { assignee: 'any', conversation: '7' } })
})
