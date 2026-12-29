import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'

import { InfoTip } from './InfoTip'

const LABEL = 'How hours are counted'

describe('InfoTip', () => {
  it('opens on press, not on hover, and closes with Esc, giving the focus back', async () => {
    const user = userEvent.setup()
    render(<InfoTip label={LABEL}>Nights don’t count.</InfoTip>)
    const button = screen.getByRole('button', { name: LABEL })
    await user.hover(button)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    await user.click(button)
    expect(await screen.findByRole('dialog', { name: LABEL })).toHaveTextContent('Nights don’t count.')
    await user.keyboard('{Escape}')
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    await waitFor(() => expect(button).toHaveFocus())
  })

  it('works by keyboard', async () => {
    const user = userEvent.setup()
    render(<InfoTip label={LABEL}>Nights don’t count.</InfoTip>)
    await user.tab()
    expect(screen.getByRole('button', { name: LABEL })).toHaveFocus()
    await user.keyboard('{Enter}')
    expect(await screen.findByRole('dialog', { name: LABEL })).toBeInTheDocument()
  })
})
