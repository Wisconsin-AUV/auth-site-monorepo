import { createBrowserRouter, Navigate } from 'react-router'
import { AppChrome, AppLayout } from '@/layouts/AppLayout'
import { AuthLayout } from '@/layouts/AuthLayout'
import { FullPageSpinner } from '@/layouts/Leave'
import { MessageLayout } from '@/layouts/MessageLayout'
import { OnSite } from '@/layouts/OnSite'
import { RequireAuth } from '@/layouts/RequireAuth'
import { VerifyLayout } from '@/layouts/VerifyLayout'
import { AccountPage } from '@/pages/AccountPage'
import { ErrorPage } from '@/pages/ErrorPage'
import { LoginPage } from '@/pages/LoginPage'
import { MyAppsPage } from '@/pages/MyAppsPage'
import { NoAccessPage } from '@/pages/NoAccessPage'
import { NotFound } from '@/pages/NotFound'
import { RegisterPage } from '@/pages/RegisterPage'
import { ResetPasswordPage } from '@/pages/ResetPasswordPage'
import { SignOutPage } from '@/pages/SignOutPage'
import { VerifyEmailPage } from '@/pages/VerifyEmailPage'

export const router = createBrowserRouter([
  {
    element: <AppChrome />,
    hydrateFallbackElement: <FullPageSpinner />,
    children: [
      {
        element: <MessageLayout />,
        children: [{ path: 'error', element: <ErrorPage /> }],
      },
      {
        element: <OnSite site="auth" />,
        children: [
          {
            element: <AuthLayout />,
            children: [
              { path: 'login', element: <LoginPage /> },
              { path: 'register', element: <RegisterPage /> },
              { path: 'reset-password', element: <ResetPasswordPage /> },
            ],
          },
          // Where people end up after signing out, whether of an app or of id.
          {
            path: 'signed-out',
            element: <Navigate to="/login" replace state={{ signedOut: true }} />,
          },
          {
            element: <MessageLayout />,
            children: [
              { path: 'sign-out', element: <SignOutPage /> },
              { path: 'no-access', element: <NoAccessPage /> },
            ],
          },
          {
            element: <VerifyLayout />,
            children: [{ path: 'verify', element: <VerifyEmailPage /> }],
          },
        ],
      },
      {
        element: <OnSite site="id" />,
        children: [
          {
            element: <RequireAuth />,
            children: [
              // Only admins see the admin panel, so nobody else downloads it.
              {
                path: 'admin',
                lazy: () =>
                  import('@/admin/AdminLayout').then((m) => ({ Component: m.AdminLayout })),
                children: [
                  { index: true, element: <Navigate to="/admin/users" replace /> },
                  {
                    path: 'users',
                    lazy: () =>
                      import('@/admin/UsersPage').then((m) => ({ Component: m.UsersPage })),
                  },
                  {
                    path: 'users/:id',
                    lazy: () =>
                      import('@/admin/UserDetailPage').then((m) => ({
                        Component: m.UserDetailPage,
                      })),
                  },
                  {
                    path: 'groups',
                    lazy: () =>
                      import('@/admin/GroupsPage').then((m) => ({ Component: m.GroupsPage })),
                  },
                  {
                    path: 'groups/:id',
                    lazy: () =>
                      import('@/admin/GroupDetailPage').then((m) => ({
                        Component: m.GroupDetailPage,
                      })),
                  },
                  {
                    path: 'apps',
                    lazy: () => import('@/admin/AppsPage').then((m) => ({ Component: m.AppsPage })),
                  },
                  {
                    path: 'apps/:id',
                    lazy: () =>
                      import('@/admin/AppDetailPage').then((m) => ({ Component: m.AppDetailPage })),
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
                    lazy: () =>
                      import('@/admin/AuditPage').then((m) => ({ Component: m.AuditPage })),
                  },
                  {
                    path: 'emails',
                    lazy: () =>
                      import('@/admin/EmailsPage').then((m) => ({ Component: m.EmailsPage })),
                  },
                  {
                    path: 'settings',
                    lazy: () =>
                      import('@/admin/SettingsPage').then((m) => ({ Component: m.SettingsPage })),
                  },
                  {
                    path: 'signing-keys',
                    lazy: () =>
                      import('@/admin/SigningKeysPage').then((m) => ({
                        Component: m.SigningKeysPage,
                      })),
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
                  { index: true, element: <MyAppsPage /> },
                  { path: 'account', element: <AccountPage /> },
                  { path: '*', element: <NotFound /> },
                ],
              },
            ],
          },
        ],
      },
    ],
  },
])
