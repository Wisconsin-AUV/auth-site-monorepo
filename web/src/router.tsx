import { createBrowserRouter, Navigate, type RouteObject } from 'react-router'
import { AppChrome } from '@/layouts/AppChrome'
import { AuthLayout } from '@/layouts/AuthLayout'
import { FullPageSpinner } from '@/layouts/Leave'
import { MessageLayout } from '@/layouts/MessageLayout'
import { OnSite } from '@/layouts/OnSite'
import { PasskeyLayout } from '@/layouts/PasskeyLayout'
import { RouteError } from '@/layouts/RouteError'
import { VerifyLayout } from '@/layouts/VerifyLayout'
import { pageData } from '@/lib/pageData'
import { ErrorPage } from '@/pages/ErrorPage'
import { LoginPage } from '@/pages/LoginPage'
import { NotFound } from '@/pages/NotFound'

// Signing in is what most people come for, so only its page is in the first download.
const signInRoutes: RouteObject[] = [
  { path: 'login', element: <LoginPage /> },
  {
    path: 'register',
    lazy: () => import('@/pages/RegisterPage').then((m) => ({ Component: m.RegisterPage })),
  },
  {
    path: 'reset-password',
    lazy: () =>
      import('@/pages/ResetPasswordPage').then((m) => ({ Component: m.ResetPasswordPage })),
  },
]

const accountRoute: RouteObject = {
  lazy: () => import('@/layouts/AppLayout').then((m) => ({ Component: m.AppLayout })),
  children: [
    {
      index: true,
      loader: pageData.myApps,
      lazy: () => import('@/pages/MyAppsPage').then((m) => ({ Component: m.MyAppsPage })),
    },
    {
      path: 'account',
      loader: pageData.account,
      lazy: () => import('@/pages/AccountPage').then((m) => ({ Component: m.AccountPage })),
    },
    { path: '*', element: <NotFound /> },
  ],
}

// Only admins see the admin panel, so nobody else downloads it.
const adminRoute: RouteObject = {
  path: 'admin',
  lazy: () => import('@/admin/AdminLayout').then((m) => ({ Component: m.AdminLayout })),
  children: [
    { index: true, element: <Navigate to="/admin/users" replace /> },
    {
      path: 'users',
      loader: pageData.users,
      lazy: () => import('@/admin/UsersPage').then((m) => ({ Component: m.UsersPage })),
    },
    {
      path: 'users/:id',
      loader: pageData.user,
      lazy: () => import('@/admin/UserDetailPage').then((m) => ({ Component: m.UserDetailPage })),
    },
    {
      path: 'attributes',
      loader: pageData.attributes,
      lazy: () => import('@/admin/AttributesPage').then((m) => ({ Component: m.AttributesPage })),
    },
    {
      path: 'groups',
      loader: pageData.groups,
      lazy: () => import('@/admin/GroupsPage').then((m) => ({ Component: m.GroupsPage })),
    },
    {
      path: 'groups/:id',
      loader: pageData.group,
      lazy: () => import('@/admin/GroupDetailPage').then((m) => ({ Component: m.GroupDetailPage })),
    },
    {
      path: 'apps',
      loader: pageData.apps,
      lazy: () => import('@/admin/AppsPage').then((m) => ({ Component: m.AppsPage })),
    },
    {
      path: 'apps/:id',
      loader: pageData.app,
      lazy: () => import('@/admin/AppDetailPage').then((m) => ({ Component: m.AppDetailPage })),
    },
    {
      path: 'invites',
      loader: pageData.invites,
      lazy: () => import('@/admin/InvitesPage').then((m) => ({ Component: m.InvitesPage })),
    },
    {
      path: 'sessions',
      loader: pageData.sessions,
      lazy: () => import('@/admin/SessionsPage').then((m) => ({ Component: m.SessionsPage })),
    },
    {
      path: 'audit',
      loader: pageData.audit,
      lazy: () => import('@/admin/AuditPage').then((m) => ({ Component: m.AuditPage })),
    },
    {
      path: 'emails',
      lazy: () => import('@/admin/EmailsPage').then((m) => ({ Component: m.EmailsPage })),
    },
    {
      path: 'settings',
      loader: pageData.settings,
      lazy: () => import('@/admin/SettingsPage').then((m) => ({ Component: m.SettingsPage })),
    },
    {
      path: 'signing-keys',
      loader: pageData.signingKeys,
      lazy: () => import('@/admin/SigningKeysPage').then((m) => ({ Component: m.SigningKeysPage })),
    },
    {
      path: 'database',
      loader: pageData.database,
      lazy: () => import('@/admin/DatabasePage').then((m) => ({ Component: m.DatabasePage })),
    },
    { path: '*', element: <NotFound /> },
  ],
}

export const routes: RouteObject[] = [
  {
    element: <AppChrome />,
    errorElement: <RouteError />,
    hydrateFallbackElement: <FullPageSpinner />,
    children: [
      {
        element: <MessageLayout />,
        children: [{ path: 'error', element: <ErrorPage /> }],
      },
      {
        element: <OnSite site="auth" />,
        children: [
          { element: <AuthLayout />, children: signInRoutes },
          // Where people end up after signing out, whether of an app or of id.
          {
            path: 'signed-out',
            element: <Navigate to="/login" replace state={{ signedOut: true }} />,
          },
          {
            element: <MessageLayout />,
            children: [
              {
                path: 'sign-out',
                lazy: () =>
                  import('@/pages/SignOutPage').then((m) => ({ Component: m.SignOutPage })),
              },
              {
                path: 'no-access',
                lazy: () =>
                  import('@/pages/NoAccessPage').then((m) => ({ Component: m.NoAccessPage })),
              },
            ],
          },
          {
            element: <PasskeyLayout />,
            children: [
              {
                path: 'passkey',
                lazy: () =>
                  import('@/pages/AddPasskeyPage').then((m) => ({ Component: m.AddPasskeyPage })),
              },
            ],
          },
          {
            element: <VerifyLayout />,
            children: [
              {
                path: 'verify',
                lazy: () =>
                  import('@/pages/VerifyEmailPage').then((m) => ({ Component: m.VerifyEmailPage })),
              },
            ],
          },
        ],
      },
      {
        element: <OnSite site="id" />,
        children: [
          {
            lazy: () => import('@/layouts/RequireAuth').then((m) => ({ Component: m.RequireAuth })),
            children: [adminRoute, accountRoute],
          },
        ],
      },
    ],
  },
]

export const router = createBrowserRouter(routes)

// The pages someone may open next.
export function likelyRoutes(signedIn: boolean, admin: boolean): RouteObject[] {
  if (!signedIn) return signInRoutes
  return admin ? [accountRoute, adminRoute] : [accountRoute]
}
