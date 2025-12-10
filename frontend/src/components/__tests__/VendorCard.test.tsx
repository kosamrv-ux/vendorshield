import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, it, expect } from 'vitest'
import { VendorCard } from '../VendorCard'
import type { VendorWithScore } from '@/api/client'

const BASE: VendorWithScore = {
  id: 'abc123',
  name: 'Acme Corp',
  slug: 'acme-corp',
  primary_domain: 'acme.com',
  tier: 1,
  is_active: true,
  created_at: '2025-01-01T00:00:00Z',
  updated_at: '2025-01-01T00:00:00Z',
  current_score: 42.5,
  score_trend: 'stable',
}

function renderCard(vendor: VendorWithScore = BASE) {
  return render(
    <MemoryRouter>
      <VendorCard vendor={vendor} />
    </MemoryRouter>,
  )
}

describe('VendorCard', () => {
  it('renders vendor name', () => {
    renderCard()
    expect(screen.getByText('Acme Corp')).toBeInTheDocument()
  })

  it('renders primary domain', () => {
    renderCard()
    expect(screen.getByText('acme.com')).toBeInTheDocument()
  })

  it('links to vendor detail page', () => {
    renderCard()
    const link = screen.getByRole('link')
    expect(link).toHaveAttribute('href', '/vendors/abc123')
  })

  it('shows tier badge with correct text', () => {
    renderCard()
    expect(screen.getByText('Tier 1')).toBeInTheDocument()
  })

  it('shows stable trend', () => {
    renderCard()
    expect(screen.getByText('stable')).toBeInTheDocument()
  })

  it('shows worsening trend for worsening vendor', () => {
    renderCard({ ...BASE, score_trend: 'worsening' })
    expect(screen.getByText('worsening')).toBeInTheDocument()
  })

  it('shows improving trend for improving vendor', () => {
    renderCard({ ...BASE, score_trend: 'improving' })
    expect(screen.getByText('improving')).toBeInTheDocument()
  })

  it('shows score badge with correct value', () => {
    renderCard()
    expect(screen.getByTitle(/42/)).toBeInTheDocument()
  })

  it('renders tier-2 badge correctly', () => {
    renderCard({ ...BASE, tier: 2 })
    expect(screen.getByText('Tier 2')).toBeInTheDocument()
  })
})
