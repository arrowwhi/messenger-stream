// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { Avatar } from './Avatar'

describe('Avatar — плашка «был(а) в сети»', () => {
  it('рисуется с lastSeenLabel и скрыта от экранного диктора', () => {
    const { container } = render(
      <Avatar name="Анна Смирнова" colorKey="u-1" lastSeenLabel="5 мин" />,
    )
    const badge = screen.getByText('5 мин')
    expect(badge.className).toContain('lastSeen')
    expect(badge.closest('[aria-hidden="true"]')).not.toBeNull()
    expect(container.querySelector('.dot')).toBeNull()
  })

  it('при online побеждает точка', () => {
    const { container } = render(
      <Avatar name="Анна Смирнова" colorKey="u-1" online lastSeenLabel="5 мин" />,
    )
    expect(screen.queryByText('5 мин')).toBeNull()
    expect(container.querySelector('.dot')).not.toBeNull()
  })

  it('пустая подпись — ни плашки, ни обёртки', () => {
    const { container } = render(<Avatar name="Анна Смирнова" colorKey="u-1" lastSeenLabel="" />)
    expect(container.querySelector('.lastSeen')).toBeNull()
    expect(container.querySelector('.presence')).toBeNull()
  })

  it('озвучиваемый аватар с плашкой: подпись — только имя', () => {
    render(<Avatar name="Анна Смирнова" colorKey="u-1" labelled lastSeenLabel="2 д" />)
    expect(screen.getByRole('img', { name: 'Анна Смирнова' })).toBeDefined()
  })
})
