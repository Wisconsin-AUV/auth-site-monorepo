import { createBrowserRouter, Navigate } from 'react-router'
import LoadingSpinner from '@/components/ui/LoadingSpinner'
import { AppChrome, AppLayout } from '@/layouts/AppLayout'
import { AuthLayout } from '@/layouts/AuthLayout'
import { MessageLayout } from '@/layouts/MessageLayout'
import { RequireAuth } from '@/layouts/RequireAuth'
import { VerifyLayout } from '@/layouts/VerifyLayout'
import { AccountPage } from '@/pages/AccountPage'
import { ErrorPage } from '@/pages/ErrorPage'
import { LoginPage } from '@/pages/LoginPage'
import { NotFound } from '@/pages/NotFound'
import { RegisterPage } from '@/pages/RegisterPage'
import { ResetPasswordPage } from '@/pages/ResetPasswordPage'
import { SignOutPage } from '@/pages/SignOutPage'
import { VerifyEmailPage } from '@/pages/VerifyEmailPage'

export const router = createBrowserRouter([
  {
    element: <AppChrome />,
    hydrateFallbackElement: (
      <div className="flex h-svh items-center justify-center">
        <LoadingSpinner />
      </div>
    ),
    children: [
      {
        element: <AuthLayout />,
        children: [
          { path: 'login', element: <LoginPage /> },
          { path: 'register', element: <RegisterPage /> },
          { path: 'reset-password', element: <ResetPasswordPage /> },
        ],
      },
      // Where the API sends people after signing them out for an app.
      {
        path: 'signed-out',
        element: <Navigate to="/login" replace state={{ signedOut: true }} />,
      },
      {
        element: <MessageLayout />,
        children: [
          { path: 'error', element: <ErrorPage /> },
          { path: 'sign-out', element: <SignOutPage /> },
        ],
      },
      {
        element: <VerifyLayout />,
        children: [{ path: 'verify', element: <VerifyEmailPage /> }],
      },
      {
        element: <RequireAuth />,
        children: [
          // Only admins see the admin panel, so nobody else downloads it.
          {
            path: 'admin',
            lazy: () => import('@/admin/AdminLayout').then((m) => ({ Component: m.AdminLayout })),
            children: [
              { index: true, element: <Navigate to="/admin/users" replace /> },
              {
                path: 'users',
                lazy: () => import('@/admin/UsersPage').then((m) => ({ Component: m.UsersPage })),
              },
              {
                path: 'users/:id',
                lazy: () =>
                  import('@/admin/UserDetailPage').then((m) => ({ Component: m.UserDetailPage })),
              },
              {
                path: 'invites',
                lazy: () =>
                  import('@/admin/InvitesPage').then((m) => ({ Component: m.InvitesPage })),
              },
              {
                path: 'sessions',
                lazy: () =>
                  import('@/admin/SessionsPage').then((m) => ({ Component: m.SessionsPage })),
              },
              {
                path: 'audit',
                lazy: () => import('@/admin/AuditPage').then((m) => ({ Component: m.AuditPage })),
              },
              {
                path: 'emails',
                lazy: () => import('@/admin/EmailsPage').then((m) => ({ Component: m.EmailsPage })),
              },
              {
                path: 'settings',
                lazy: () =>
                  import('@/admin/SettingsPage').then((m) => ({ Component: m.SettingsPage })),
              },
              {
                path: 'database',
                lazy: () =>
                  import('@/admin/DatabasePage').then((m) => ({ Component: m.DatabasePage })),
              },
              { path: '*', element: <NotFound /> },
            ],
          },
          {
            element: <AppLayout />,
            children: [
              { index: true, element: <Navigate to="/account" replace /> },
              { path: 'account', element: <AccountPage /> },
              { path: '*', element: <NotFound /> },
            ],
          },
        ],
      },
    ],
  },
])
