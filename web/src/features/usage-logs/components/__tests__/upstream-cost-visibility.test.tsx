import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

import { LogUpstreamCost } from '../log-cost-display'

function otherWithCost() {
  return {
    admin_info: {
      upstream_cost_quota: 45,
      upstream_price_ratio: 1.25,
      upstream_cost_quota_per_unit: 500000,
    },
  } as never
}

describe('LogUpstreamCost', () => {
  it('reads the snapshot out of admin_info, where the relay writes it', () => {
    render(<LogUpstreamCost other={otherWithCost()} />)
    // The label is "Cost" and the figure is the converted quota.
    expect(screen.getByText(/Cost/)).toBeInTheDocument()
  })

  it('renders nothing when the snapshot sits at the top level', () => {
    // A payload shaped like the pre-fix one must not paint a cost line: the
    // number is admin-only and belongs under admin_info.
    render(
      <LogUpstreamCost
        other={{ upstream_cost_quota: 45 } as never}
      />
    )
    expect(screen.queryByText(/Cost/)).not.toBeInTheDocument()
  })

  it('renders nothing for a channel with no multiplier', () => {
    render(<LogUpstreamCost other={{ admin_info: {} } as never} />)
    expect(screen.queryByText(/Cost/)).not.toBeInTheDocument()
  })
})
