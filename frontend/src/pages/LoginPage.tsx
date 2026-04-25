import { useState } from 'react'
import type { FormEvent } from 'react'
import { Link } from 'react-router-dom'
import sabaiHorLogo from '../img/SabaiHorLogo.png'
import './LoginPage.css'

export function LoginPage() {
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')

  function handleSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    // Wire to your auth API when ready
  }

  return (
    <div className="login-page">
      <div className="login-card">
        <header className="login-header">
          <img
            src={sabaiHorLogo}
            alt="SabaiHor — สบายหอ"
            className="login-logo"
          />
          <p className="login-tagline">Apartment Management for Owners</p>
          <h1 className="login-title">Sign in</h1>
        </header>

        <form className="login-form" onSubmit={handleSubmit} noValidate>
          <label className="login-field">
            <span className="login-label">Email</span>
            <input
              type="email"
              name="email"
              autoComplete="email"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              placeholder="you@example.com"
              required
            />
          </label>
          <label className="login-field">
            <span className="login-label">Password</span>
            <input
              type="password"
              name="password"
              autoComplete="current-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="••••••••"
              required
            />
          </label>
          <div className="login-row">
            <label className="login-remember">
              <input type="checkbox" name="remember" />
              <span>Remember me</span>
            </label>
            <button type="button" className="login-link-btn">
              Forgot password?
            </button>
          </div>
          <button type="submit" className="login-submit">
            Log in
          </button>
        </form>

        <p className="login-footer">
          <Link to="/" className="login-back">
            ← Back to home
          </Link>
        </p>
      </div>
    </div>
  )
}
