import { useState } from 'react';
import { Alert, Anchor, Button, Center, Divider, Paper, PasswordInput, PinInput, Stack, Text, TextInput, Title } from '@mantine/core';
import { IconFingerprint } from '@tabler/icons-react';
import { api, ApiError, type AppMe, type MfaChallenge } from '../api';
import { assertWith, passkeysSupported } from '../webauthn';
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
  const [busy, setBusy] = useState<'password' | 'passkey' | null>(null);
  const [challenge, setChallenge] = useState<MfaChallenge | null>(null);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setBusy('password');
    setError(null);
    try {
      const r = await api.post<AppMe | MfaChallenge>('/api/app/login', { username, password });
      if ('mfaRequired' in r) setChallenge(r);
      else onLogin(r);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }

  async function passkey() {
    setBusy('passkey');
    setError(null);
    try {
      onLogin(await assertWith<AppMe>('/api/app/login/passkey/begin', '/api/app/login/passkey/finish'));
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }

  if (challenge)
    return (
      <AuthCard subtitle="Confirm it's you with your second factor.">
        <SecondFactor
          methods={challenge.methods}
          onDone={onLogin}
          onRestart={(msg) => {
            setChallenge(null);
            setPassword('');
            setError(msg ?? null);
          }}
        />
      </AuthCard>
    );

  return (
    <AuthCard subtitle="Sign in to manage your MinIO servers.">
      {passkeysSupported() && (
        <>
          <Button variant="default" leftSection={<IconFingerprint size={18} />} onClick={() => void passkey()} loading={busy === 'passkey'} disabled={busy === 'password'} fullWidth>
            Sign in with a passkey
          </Button>
          <Divider label="or with your password" labelPosition="center" />
        </>
      )}
      <form onSubmit={submit}>
        <Stack>
          {error && <Alert color="red">{error}</Alert>}
          <TextInput label="Username" value={username} onChange={(e) => setUsername(e.currentTarget.value)} required autoFocus autoComplete="username webauthn" />
          <PasswordInput label="Password" value={password} onChange={(e) => setPassword(e.currentTarget.value)} required autoComplete="current-password" />
          <Button type="submit" loading={busy === 'password'} disabled={busy === 'passkey'} fullWidth>
            Sign in
          </Button>
        </Stack>
      </form>
    </AuthCard>
  );
}

type Method = 'totp' | 'passkey' | 'recovery';

function SecondFactor({
  methods,
  onDone,
  onRestart,
}: {
  methods: MfaChallenge['methods'];
  onDone: (me: AppMe) => void;
  onRestart: (msg?: string) => void;
}) {
  const [method, setMethod] = useState<Method>(methods.totp ? 'totp' : methods.passkey ? 'passkey' : 'recovery');
  const [code, setCode] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function run(fn: () => Promise<AppMe>) {
    setBusy(true);
    setError(null);
    try {
      onDone(await fn());
    } catch (err) {
      // 401: the pending sign-in is gone (expired or too many attempts).
      if (err instanceof ApiError && err.status === 401) onRestart(err.message);
      else setError((err as Error).message);
      setCode('');
    } finally {
      setBusy(false);
    }
  }

  const submitCode = (c: string, m: Method) => run(() => api.post<AppMe>('/api/app/login/mfa', { method: m, code: c }));
  const usePasskey = () => run(() => assertWith<AppMe>('/api/app/login/mfa/passkey/begin', '/api/app/login/mfa/passkey/finish'));

  const others = (['totp', 'passkey', 'recovery'] as Method[]).filter((m) => m !== method && methods[m]);
  const label: Record<Method, string> = { totp: 'Use your authenticator app', passkey: 'Use a passkey or security key', recovery: 'Use a recovery code' };

  return (
    <Stack>
      {error && <Alert color="red">{error}</Alert>}
      {method === 'totp' && (
        <Stack gap="xs" align="center">
          <Text size="sm">Enter the 6-digit code from your authenticator app.</Text>
          <PinInput
            length={6}
            type="number"
            oneTimeCode
            autoFocus
            value={code}
            onChange={setCode}
            onComplete={(v) => void submitCode(v, 'totp')}
            disabled={busy}
            aria-label="Authentication code"
          />
        </Stack>
      )}
      {method === 'passkey' && (
        <Button leftSection={<IconFingerprint size={18} />} onClick={() => void usePasskey()} loading={busy} fullWidth>
          Use passkey
        </Button>
      )}
      {method === 'recovery' && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void submitCode(code, 'recovery');
          }}
        >
          <Stack gap="xs">
            <TextInput
              label="Recovery code"
              description="Each code works once."
              placeholder="xxxxx-xxxxx"
              value={code}
              onChange={(e) => setCode(e.currentTarget.value)}
              autoFocus
              autoComplete="one-time-code"
              required
            />
            <Button type="submit" loading={busy} fullWidth>
              Verify
            </Button>
          </Stack>
        </form>
      )}
      <Stack gap={4}>
        {others.map((m) => (
          <Anchor
            key={m}
            component="button"
            type="button"
            size="sm"
            onClick={() => {
              setMethod(m);
              setCode('');
              setError(null);
            }}
          >
            {label[m]}
          </Anchor>
        ))}
        <Anchor component="button" type="button" size="sm" c="dimmed" onClick={() => onRestart()}>
          Back to sign-in
        </Anchor>
      </Stack>
    </Stack>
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
