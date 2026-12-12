import { useState } from 'react';
import { Alert, Button, Center, Paper, PasswordInput, Stack, Text, TextInput, Title } from '@mantine/core';
import { api, type AppMe } from '../api';
import { GitHubLink } from '../components/Footer';

function AuthCard({ subtitle, children }: { subtitle: string; children: React.ReactNode }) {
  return (
    <Center mih="100vh" p="md" bg="var(--mantine-color-body)">
      <Paper withBorder shadow="md" p="xl" w={420} maw="100%">
        <Stack>
          <Stack gap={4} align="center">
            <img src="/favicon.svg" width={44} height={44} alt="" />
            <Title order={3}>MinIO Manager</Title>
            <Text size="sm" c="dimmed" ta="center">
              {subtitle}
            </Text>
          </Stack>
          {children}
          <Center>
            <GitHubLink />
          </Center>
        </Stack>
      </Paper>
    </Center>
  );
}

export default function Login({ onLogin }: { onLogin: (me: AppMe) => void }) {
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      onLogin(await api.post<AppMe>('/api/app/login', { username, password }));
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <AuthCard subtitle="Sign in to manage your MinIO servers.">
      <form onSubmit={submit}>
        <Stack>
          {error && <Alert color="red">{error}</Alert>}
          <TextInput label="Username" value={username} onChange={(e) => setUsername(e.currentTarget.value)} required autoFocus autoComplete="username" />
          <PasswordInput label="Password" value={password} onChange={(e) => setPassword(e.currentTarget.value)} required autoComplete="current-password" />
          <Button type="submit" loading={busy} fullWidth>
            Sign in
          </Button>
        </Stack>
      </form>
    </AuthCard>
  );
}

export function Setup({ onDone }: { onDone: (me: AppMe) => void }) {
  const [token, setToken] = useState('');
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [confirm, setConfirm] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (password !== confirm) {
      setError('The passwords do not match.');
      return;
    }
    setBusy(true);
    setError(null);
    try {
      onDone(await api.post<AppMe>('/api/app/setup', { token, username, password }));
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <AuthCard subtitle="Welcome! Create the first account. It becomes the app administrator.">
      <form onSubmit={submit}>
        <Stack>
          {error && <Alert color="red">{error}</Alert>}
          <TextInput
            label="Setup token"
            description="Printed in the container logs on start (or set with SETUP_TOKEN)."
            value={token}
            onChange={(e) => setToken(e.currentTarget.value)}
            required
            autoFocus
            autoComplete="off"
          />
          <TextInput label="Username" value={username} onChange={(e) => setUsername(e.currentTarget.value)} required autoComplete="username" />
          <PasswordInput label="Password" description="At least 10 characters." value={password} onChange={(e) => setPassword(e.currentTarget.value)} required autoComplete="new-password" />
          <PasswordInput label="Confirm password" value={confirm} onChange={(e) => setConfirm(e.currentTarget.value)} required autoComplete="new-password" />
          <Alert color="yellow" variant="light">
            Your saved MinIO secret keys are encrypted with this password. If you forget it, an administrator can reset it, but you will have to enter the server
            credentials again.
          </Alert>
          <Button type="submit" loading={busy} fullWidth>
            Create account
          </Button>
        </Stack>
      </form>
    </AuthCard>
  );
}
