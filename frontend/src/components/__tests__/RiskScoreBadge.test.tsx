import { describe, it, expect } from 'vitest'
import { render, screen } from '@testing-library/react'
import { RiskScoreBadge, scoreToSeverityLabel } from '../RiskScoreBadge'

describe('RiskScoreBadge', () => {
  it('renders — for null score', () => {
    render(<RiskScoreBadge score={null} />)
    expect(screen.getByText('—')).toBeInTheDocument()
  })

  it('renders — for undefined score', () => {
    render(<RiskScoreBadge score={undefined} />)
    expect(screen.getByText('—')).toBeInTheDocument()
  })

  it('renders the score formatted to one decimal', () => {
    render(<RiskScoreBadge score={74.231} />)
    expect(screen.getByText('74.2')).toBeInTheDocument()
  })

  it('displays 0.0 for a zero score', () => {
    render(<RiskScoreBadge score={0} />)
    expect(screen.getByText('0.0')).toBeInTheDocument()
  })

  it('includes a meaningful title attribute', () => {
    render(<RiskScoreBadge score={85} />)
    const badge = screen.getByText('85.0')
    expect(badge).toHaveAttribute('title', expect.stringContaining('85.0'))
    expect(badge).toHaveAttribute('title', expect.stringContaining('Critical'))
  })
})

describe('scoreToSeverityLabel', () => {
  it('returns Unknown for null', () => {
    expect(scoreToSeverityLabel(null)).toBe('Unknown')
  })

  it('returns Low for score 0', () => {
    expect(scoreToSeverityLabel(0)).toBe('Low')
  })

  it('returns Low for score 25', () => {
    expect(scoreToSeverityLabel(25)).toBe('Low')
  })

  it('returns Medium for score 26', () => {
    expect(scoreToSeverityLabel(26)).toBe('Medium')
  })

  it('returns Medium for score 50', () => {
    expect(scoreToSeverityLabel(50)).toBe('Medium')
  })

  it('returns High for score 51', () => {
    expect(scoreToSeverityLabel(51)).toBe('High')
  })

  it('returns High for score 75', () => {
    expect(scoreToSeverityLabel(75)).toBe('High')
  })

  it('returns Critical for score 76', () => {
    expect(scoreToSeverityLabel(76)).toBe('Critical')
  })

  it('returns Critical for score 100', () => {
    expect(scoreToSeverityLabel(100)).toBe('Critical')
  })
})
