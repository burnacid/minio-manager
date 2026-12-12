import { useCallback, useEffect, useState } from 'react';
import { NavLink as RouterLink, Navigate, Route, Routes, useLocation, useMatch, useNavigate } from 'react-router-dom';
import {
  ActionIcon,
  Alert,
  AppShell,
  Badge,
  Burger,
  Button,
  Center,
  Divider,
  Group,
  Loader,
  Menu,
  NavLink,
  Paper,
  Select,
  Stack,
  Text,
  Tooltip,
  UnstyledButton,
  useComputedColorScheme,
  useMantineColorScheme,
} from '@mantine/core';
import { useDisclosure } from '@mantine/hooks';
import {
  IconAlertTriangle,
  IconBucket,
  IconChevronDown,
  IconDashboard,
  IconKey,
  IconLayoutGrid,
  IconLogout,
  IconMoon,
  IconServer,
  IconShieldLock,
  IconSun,
  IconUser,
  IconUserCircle,
  IconUsers,
  IconUsersGroup,
} from '@tabler/icons-react';
import { api, setActiveServer, setMfaSetupRequiredHandler, setUnauthorizedHandler, type AppMe, type Me, type Permissions, type ServerEntry } from './api';
import { AppContext, ServerContext, useApp } from './auth';
import Login, { Setup } from './pages/Login';
import Overview from './pages/Overview';
import Servers from './pages/Servers';
import Account from './pages/Account';
import AppUsers from './pages/AppUsers';
import Footer from './components/Footer';
import SecuritySettings from './components/Security';
import Dashboard from './pages/Dashboard';
import Users from './pages/Users';
import UserDetail from './pages/UserDetail';
import Groups from './pages/Groups';
import GroupDetail from './pages/GroupDetail';
import Policies from './pages/Policies';
import PolicyEditor from './pages/PolicyEditor';
import AccessKeys from './pages/AccessKeys';
import Buckets from './pages/Buckets';
import BucketDetail from './pages/BucketDetail';

const serverNav: { to: string; label: string; icon: typeof IconUser; perm?: keyof Permissions }[] = [
  { to: '', label: 'Dashboard', icon: IconDashboard },
  { to: '/users', label: 'Users', icon: IconUser, perm: 'users' },
  { to: '/groups', label: 'Groups', icon: IconUsersGroup, perm: 'groups' },
  { to: '/policies', label: 'Policies', icon: IconShieldLock, perm: 'policies' },
  { to: '/access-keys', label: 'Access keys', icon: IconKey, perm: 'accessKeys' },
  { to: '/buckets', label: 'Buckets', icon: IconBucket, perm: 'buckets' },
];

export default function App() {
  // undefined = loading; null = logged out; 'setup' = no accounts exist yet
  const [app, setApp] = useState<AppMe | null | 'setup' | undefined>(undefined);
  const [servers, setServers] = useState<ServerEntry[] | null>(null);

  const refreshMe = useCallback(() => {
    api
      .get<AppMe>('/api/app/me')
      .then(setApp)
      .catch(() => undefined);
  }, []);

  useEffect(() => {
    setUnauthorizedHandler(() => setApp(null));
    setMfaSetupRequiredHandler(refreshMe);
    (async () => {
      try {
        const st = await api.get<{ setupRequired: boolean }>('/api/app/status');
        if (st.setupRequired) return setApp('setup');
        setApp(await api.get<AppMe>('/api/app/me'));
      } catch {
        setApp(null);
      }
    })();
  }, [refreshMe]);

  const reloadServers = useCallback(async () => {
    try {
      setServers(await api.get<ServerEntry[]>('/api/app/servers'));
    } catch {
      setServers((s) => s ?? []);
    }
  }, []);

  const loggedIn = app && app !== 'setup' && !app.mfaSetupRequired;
  useEffect(() => {
    if (loggedIn) void reloadServers();
    else setServers(null);
  }, [loggedIn, reloadServers]);

  const logout = useCallback(async () => {
    await api.post('/api/app/logout').catch(() => undefined);
    setActiveServer(null);
    setApp(null);
  }, []);

  if (app === undefined || (loggedIn && servers === null))
    return (
      <Center h="100vh">
        <Loader />
      </Center>
    );
  if (app === 'setup') return <Setup onDone={setApp} />;
  if (app === null) return <Login onLogin={setApp} />;
  if (app.mfaSetupRequired)
    return (
      <AppContext.Provider value={{ app, servers: [], reloadServers, refreshMe, logout }}>
        <MfaSetupScreen />
      </AppContext.Provider>
    );

  return (
    <AppContext.Provider value={{ app, servers: servers ?? [], reloadServers, refreshMe, logout }}>
      <Shell />
    </AppContext.Provider>
  );
}

function ColorToggle() {
  const { setColorScheme } = useMantineColorScheme();
  const scheme = useComputedColorScheme('light');
  return (
    <Tooltip label="Toggle dark mode">
      <ActionIcon variant="subtle" color="gray" onClick={() => setColorScheme(scheme === 'dark' ? 'light' : 'dark')} aria-label="Toggle dark mode">
        {scheme === 'dark' ? <IconSun size={18} /> : <IconMoon size={18} />}
      </ActionIcon>
    </Tooltip>
  );
}

type ServerState = { sid: string; me?: Me; error?: string };

function Shell() {
  const { app, servers, logout } = useApp();
  const [opened, { toggle, close }] = useDisclosure();
  const location = useLocation();
  const navigate = useNavigate();
  const sid = useMatch('/s/:sid/*')?.params.sid ?? null;
  const server = servers.find((s) => s.id === sid) ?? null;
  // Must be set before child pages run their effects, so set it during render.
  setActiveServer(server?.id ?? null);

  const [srv, setSrv] = useState<ServerState | null>(null);
  const loadServer = useCallback(async (id: string) => {
    setSrv({ sid: id });
    try {
      const me = await api.get<Me>(`/api/s/${encodeURIComponent(id)}/me`);
      setSrv((cur) => (cur?.sid === id ? { sid: id, me } : cur));
    } catch (e) {
      setSrv((cur) => (cur?.sid === id ? { sid: id, error: (e as Error).message } : cur));
    }
  }, []);
  useEffect(() => {
    if (server) void loadServer(server.id);
    else setSrv(null);
  }, [server, loadServer]);

  useEffect(close, [location.pathname, close]);

  const current = srv && srv.sid === sid ? srv : null;
  const me = current?.me ?? null;

  function switchServer(id: string | null) {
    if (!id) return;
    // Keep the section (e.g. /users) but not a detail page that may not exist on the other server.
    const section = sid ? location.pathname.replace(`/s/${sid}`, '').split('/')[1] : '';
    navigate(`/s/${id}${section ? '/' + section : ''}`);
  }

  const shell = (
    <AppShell header={{ height: 56 }} footer={{ height: 32 }} navbar={{ width: 240, breakpoint: 'sm', collapsed: { mobile: !opened } }} padding="lg">
      <AppShell.Header>
        <Group h="100%" px="md" justify="space-between" wrap="nowrap">
          <Group gap="sm" wrap="nowrap">
            <Burger opened={opened} onClick={toggle} hiddenFrom="sm" size="sm" />
            <UnstyledButton component={RouterLink} to="/">
              <Group gap="sm" wrap="nowrap">
                <img src="/favicon.svg" width={26} height={26} alt="" />
                <Text fw={700} visibleFrom="xs">
                  MinIO Manager
                </Text>
              </Group>
            </UnstyledButton>
            {servers.length > 0 && (
              <Select
                ml="md"
                w={230}
                visibleFrom="sm"
                placeholder="Choose a server…"
                leftSection={<IconServer size={16} />}
                data={servers.map((s) => ({ value: s.id, label: s.name }))}
                value={sid}
                onChange={switchServer}
                allowDeselect={false}
                searchable={servers.length > 6}
                aria-label="Active server"
              />
            )}
          </Group>
          <Group gap="xs" wrap="nowrap">
            <ColorToggle />
            <Menu position="bottom-end" width={200}>
              <Menu.Target>
                <UnstyledButton>
                  <Group gap={6} wrap="nowrap">
                    <IconUserCircle size={20} stroke={1.6} />
                    <Text size="sm" fw={500}>
                      {app.username}
                    </Text>
                    <IconChevronDown size={14} />
                  </Group>
                </UnstyledButton>
              </Menu.Target>
              <Menu.Dropdown>
                <Menu.Item leftSection={<IconUserCircle size={16} />} component={RouterLink} to="/account">
                  Account
                </Menu.Item>
                {app.isAdmin && (
                  <Menu.Item leftSection={<IconUsers size={16} />} component={RouterLink} to="/app-users">
                    App users
                  </Menu.Item>
                )}
                <Menu.Divider />
                <Menu.Item leftSection={<IconLogout size={16} />} onClick={logout} color="red">
                  Log out
                </Menu.Item>
              </Menu.Dropdown>
            </Menu>
          </Group>
        </Group>
      </AppShell.Header>
      <AppShell.Navbar p="xs">
        <NavLink component={RouterLink} to="/" label="Overview" leftSection={<IconLayoutGrid size={18} stroke={1.6} />} active={location.pathname === '/'} style={navStyle} />
        <NavLink
          component={RouterLink}
          to="/servers"
          label="Servers"
          leftSection={<IconServer size={18} stroke={1.6} />}
          active={location.pathname.startsWith('/servers')}
          style={navStyle}
        />
        {server && (
          <>
            <Divider my="sm" />
            <Stack gap={2} px="sm" mb={6}>
              <Text size="xs" c="dimmed" tt="uppercase" fw={700} truncate>
                {server.name}
              </Text>
              {me && (
                <Group gap={6}>
                  <Text size="xs" ff="monospace" truncate maw={140}>
                    {me.accessKey}
                  </Text>
                  <Badge size="xs" variant="light" color={me.isAdmin ? 'red' : 'gray'}>
                    {me.isAdmin ? 'admin' : 'user'}
                  </Badge>
                </Group>
              )}
            </Stack>
            {me &&
              serverNav
                .filter((n) => !n.perm || me.permissions[n.perm])
                .map((n) => {
                  const to = `/s/${server.id}${n.to}`;
                  return (
                    <NavLink
                      key={n.label}
                      component={RouterLink}
                      to={to}
                      end={n.to === ''}
                      label={n.label}
                      leftSection={<n.icon size={18} stroke={1.6} />}
                      active={n.to === '' ? location.pathname === to : location.pathname.startsWith(to)}
                      style={navStyle}
                    />
                  );
                })}
          </>
        )}
      </AppShell.Navbar>
      <AppShell.Footer>
        <Footer />
      </AppShell.Footer>
      <AppShell.Main>
        <Routes>
          <Route path="/" element={<Overview />} />
          <Route path="/servers" element={<Servers />} />
          <Route path="/account" element={<Account />} />
          {app.isAdmin && <Route path="/app-users" element={<AppUsers />} />}
          <Route path="/s/:sid/*" element={<ServerScope server={server} state={current} retry={() => server && loadServer(server.id)} />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
      </AppShell.Main>
    </AppShell>
  );

  return me && server ? <ServerContext.Provider value={{ server, me }}>{shell}</ServerContext.Provider> : shell;
}

const navStyle = { borderRadius: 'var(--mantine-radius-md)' };

function ServerScope({ server, state, retry }: { server: ServerEntry | null; state: ServerState | null; retry: () => void }) {
  if (!server)
    return (
      <Alert color="red" title="Server not found" icon={<IconAlertTriangle size={18} />}>
        This server does not exist (anymore) in your account.{' '}
        <Text component={RouterLink} to="/" c="blue" inherit>
          Back to the overview
        </Text>
      </Alert>
    );
  if (!state || (!state.me && !state.error))
    return (
      <Center py="xl">
        <Loader />
      </Center>
    );
  if (state.error)
    return (
      <Alert color="red" title={`Cannot open ${server.name}`} icon={<IconAlertTriangle size={18} />}>
        <Stack gap="sm">
          <Text size="sm">{state.error}</Text>
          <Group gap="xs">
            <Button size="xs" variant="light" onClick={retry}>
              Retry
            </Button>
            <Button size="xs" variant="default" component={RouterLink} to={`/servers?edit=${server.id}`}>
              Edit connection
            </Button>
          </Group>
        </Stack>
      </Alert>
    );
  const p = state.me!.permissions;
  // Remount pages when switching servers so no data of the previous server lingers.
  return (
    <Routes key={server.id}>
      <Route index element={<Dashboard />} />
      {p.users && <Route path="users" element={<Users />} />}
      {p.users && <Route path="users/:name" element={<UserDetail />} />}
      {p.groups && <Route path="groups" element={<Groups />} />}
      {p.groups && <Route path="groups/:name" element={<GroupDetail />} />}
      {p.policies && <Route path="policies" element={<Policies />} />}
      {p.policies && <Route path="policies/new" element={<PolicyEditor />} />}
      {p.policies && <Route path="policies/:name" element={<PolicyEditor />} />}
      {p.accessKeys && <Route path="access-keys" element={<AccessKeys />} />}
      {p.buckets && <Route path="buckets" element={<Buckets />} />}
      {p.buckets && <Route path="buckets/:bucket/*" element={<BucketDetail />} />}
      <Route path="*" element={<Navigate to={`/s/${server.id}`} replace />} />
    </Routes>
  );
}

/** Shown when an administrator requires MFA and this account has none yet. */
function MfaSetupScreen() {
  const { app, refreshMe, logout } = useApp();
  return (
    <Center mih="100vh" p="md" bg="var(--mantine-color-body)">
      <Stack w={640} maw="100%">
        <Group justify="space-between">
          <Group gap="sm">
            <img src="/favicon.svg" width={30} height={30} alt="" />
            <Text fw={700} size="lg">
              Set up two-factor authentication
            </Text>
          </Group>
          <Button variant="subtle" color="gray" leftSection={<IconLogout size={16} />} onClick={logout}>
            Log out
          </Button>
        </Group>
        <Alert color="blue" variant="light">
          Hi {app.username}. An administrator requires two-factor authentication for every account. Add a passkey or an authenticator app to continue.
        </Alert>
        <Paper withBorder p="lg">
          <SecuritySettings onChange={refreshMe} />
        </Paper>
      </Stack>
    </Center>
  );
}
