import { useEffect, useRef, useState } from 'react';
import {
  ActionIcon,
  Alert,
  Badge,
  Button,
  Card,
  Center,
  Code,
  Group,
  Image,
  Loader,
  Modal,
  PasswordInput,
  PinInput,
  SimpleGrid,
  Stack,
  Text,
  TextInput,
  Title,
  Tooltip,
} from '@mantine/core';
import { IconDeviceMobile, IconDownload, IconFingerprint, IconKey, IconLockOpen, IconPencil, IconPlus, IconShieldCheck, IconTrash } from '@tabler/icons-react';
import QRCode from 'qrcode';
import { api, type PasskeyInfo, type Security as SecurityT } from '../api';
import { act, formatDate, LoadState, notifyErr, notifyOk, useLoad } from '../util';
import { assertWith, defaultPasskeyName, passkeysSupported, registerWith } from '../webauthn';
import { Copy } from './common';

/** Asks for the current password before a sensitive change. */
function PasswordPrompt({
  title,
  message,
  confirm,
  opened,
  onClose,
  onConfirm,
}: {
  title: string;
  message: React.ReactNode;
  confirm: string;
  opened: boolean;
  onClose: () => void;
  onConfirm: (password: string) => Promise<boolean>;
}) {
  const [pw, setPw] = useState('');
  const [busy, setBusy] = useState(false);
  useEffect(() => setPw(''), [opened]);
  return (
    <Modal opened={opened} onClose={onClose} title={title}>
      <form
        onSubmit={async (e) => {
          e.preventDefault();
          setBusy(true);
          const okay = await onConfirm(pw);
          setBusy(false);
          if (okay) onClose();
        }}
      >
        <Stack>
          <Text size="sm">{message}</Text>
          <PasswordInput label="Current password" value={pw} onChange={(e) => setPw(e.currentTarget.value)} required data-autofocus autoComplete="current-password" />
          <Group justify="flex-end">
            <Button variant="default" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" color="red" loading={busy}>
              {confirm}
            </Button>
          </Group>
        </Stack>
      </form>
    </Modal>
  );
}

export function RecoveryCodesModal({ codes, onClose }: { codes: string[] | null; onClose: () => void }) {
  const text = (codes ?? []).join('\n');
  return (
    <Modal opened={!!codes} onClose={onClose} title="Save your recovery codes" closeOnClickOutside={false} size="md">
      <Stack>
        <Text size="sm">
          If you lose your phone or passkey, each of these codes lets you sign in once. They are shown <b>only now</b>: store them in your password manager or
          print them.
        </Text>
        <SimpleGrid cols={2} spacing="xs">
          {(codes ?? []).map((c) => (
            <Code key={c} ta="center" fz="md" py={4}>
              {c}
            </Code>
          ))}
        </SimpleGrid>
        <Group justify="space-between">
          <Group gap="xs">
            <Copy value={text} />
            <Button
              variant="default"
              size="xs"
              leftSection={<IconDownload size={14} />}
              onClick={() => {
                const a = document.createElement('a');
                a.href = URL.createObjectURL(new Blob([`MinIO Manager recovery codes\n\n${text}\n`], { type: 'text/plain' }));
                a.download = 'minio-manager-recovery-codes.txt';
                a.click();
                URL.revokeObjectURL(a.href);
              }}
            >
              Download
            </Button>
          </Group>
          <Button onClick={onClose}>I've saved them</Button>
        </Group>
      </Stack>
    </Modal>
  );
}

function TotpSetupModal({ opened, onClose, onDone }: { opened: boolean; onClose: () => void; onDone: (codes: string[]) => void }) {
  const [setup, setSetup] = useState<{ secret: string; uri: string } | null>(null);
  const [qr, setQr] = useState<string | null>(null);
  const [code, setCode] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!opened) return;
    setSetup(null);
    setQr(null);
    setCode('');
    setError(null);
    api
      .post<{ secret: string; uri: string }>('/api/app/me/totp/setup')
      .then(async (s) => {
        setSetup(s);
        setQr(await QRCode.toDataURL(s.uri, { margin: 1, width: 220 }));
      })
      .catch((e) => setError((e as Error).message));
  }, [opened]);

  async function enable(c: string) {
    setBusy(true);
    setError(null);
    try {
      const r = await api.post<{ recoveryCodes: string[] | null }>('/api/app/me/totp/enable', { code: c });
      notifyOk('Authenticator app enabled');
      onDone(r.recoveryCodes ?? []);
    } catch (e) {
      setError((e as Error).message);
      setCode('');
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal opened={opened} onClose={onClose} title="Set up an authenticator app">
      <Stack>
        {error && <Alert color="red">{error}</Alert>}
        <Text size="sm">1. Scan this QR code with Google Authenticator, Microsoft Authenticator, Bitwarden, 1Password or a similar app.</Text>
        <Center>{qr ? <Image src={qr} w={220} h={220} alt="QR code for your authenticator app" radius="sm" /> : <Loader my="xl" />}</Center>
        {setup && (
          <Stack gap={4}>
            <Text size="xs" c="dimmed">
              Can't scan? Enter this key manually:
            </Text>
            <Group gap="xs" wrap="nowrap">
              <Code style={{ wordBreak: 'break-all' }}>{setup.secret.replace(/(.{4})/g, '$1 ').trim()}</Code>
              <Copy value={setup.secret} />
            </Group>
          </Stack>
        )}
        <Text size="sm">2. Enter the 6-digit code the app shows.</Text>
        <Center>
          <PinInput length={6} type="number" oneTimeCode value={code} onChange={setCode} onComplete={(v) => void enable(v)} disabled={busy || !setup} aria-label="Code" />
        </Center>
      </Stack>
    </Modal>
  );
}

function PasskeyRow({ pk, onChanged, onRemove }: { pk: PasskeyInfo; onChanged: () => void; onRemove: () => void }) {
  const [editing, setEditing] = useState(false);
  const [name, setName] = useState(pk.name);
  const [busy, setBusy] = useState(false);

  async function enablePasswordless() {
    setBusy(true);
    try {
      const r = await assertWith<{ passwordless: boolean }>(`/api/app/me/passkeys/${pk.id}/unlock/begin`, `/api/app/me/passkeys/${pk.id}/unlock/finish`);
      if (r.passwordless) notifyOk('Passwordless sign-in enabled for this passkey');
      else notifyErr(new Error('This passkey or browser does not support unlocking (PRF). It keeps working as a second factor.'));
      onChanged();
    } catch (e) {
      notifyErr(e);
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card withBorder padding="sm">
      <Group justify="space-between" wrap="nowrap">
        <Group gap="sm" wrap="nowrap" style={{ minWidth: 0 }}>
          <IconFingerprint size={22} stroke={1.5} />
          <Stack gap={0} style={{ minWidth: 0 }}>
            {editing ? (
              <form
                onSubmit={async (e) => {
                  e.preventDefault();
                  if (await act(() => api.put(`/api/app/me/passkeys/${pk.id}`, { name }), 'Passkey renamed')) {
                    setEditing(false);
                    onChanged();
                  }
                }}
              >
                <TextInput size="xs" value={name} onChange={(e) => setName(e.currentTarget.value)} autoFocus onBlur={() => setEditing(false)} maxLength={64} />
              </form>
            ) : (
              <Text fw={500} truncate>
                {pk.name}
              </Text>
            )}
            <Text size="xs" c="dimmed">
              Added {formatDate(pk.createdAt)}
              {pk.lastUsedAt ? ` · last used ${formatDate(pk.lastUsedAt)}` : ''}
            </Text>
          </Stack>
        </Group>
        <Group gap={4} wrap="nowrap">
          {pk.passwordless ? (
            <Tooltip label="Can sign in without a password and unlocks your saved credentials">
              <Badge color="teal" variant="light">
                passwordless
              </Badge>
            </Tooltip>
          ) : (
            <Tooltip label="Try to enable passwordless sign-in (needs PRF support)">
              <Button size="compact-xs" variant="light" leftSection={<IconLockOpen size={12} />} onClick={() => void enablePasswordless()} loading={busy}>
                2nd factor only
              </Button>
            </Tooltip>
          )}
          <Tooltip label="Rename">
            <ActionIcon variant="subtle" onClick={() => setEditing(true)} aria-label="Rename">
              <IconPencil size={16} />
            </ActionIcon>
          </Tooltip>
          <Tooltip label="Remove">
            <ActionIcon variant="subtle" color="red" onClick={onRemove} aria-label="Remove">
              <IconTrash size={16} />
            </ActionIcon>
          </Tooltip>
        </Group>
      </Group>
    </Card>
  );
}

/** Passkeys, authenticator app and recovery codes of the logged-in user. */
export default function SecuritySettings({ onChange }: { onChange?: () => void }) {
  const { data, error, loading, reload } = useLoad(() => api.get<SecurityT>('/api/app/me/security'));
  const [totpOpen, setTotpOpen] = useState(false);
  const [codes, setCodes] = useState<string[] | null>(null);
  const [prompt, setPrompt] = useState<null | { kind: 'totp' } | { kind: 'recovery' } | { kind: 'passkey'; pk: PasskeyInfo }>(null);
  const [adding, setAdding] = useState(false);
  const [naming, setNaming] = useState<string | null>(null);

  // While new recovery codes are shown, tell the parent about the change only
  // after they are closed: the parent may leave this screen (forced setup).
  const codesShown = useRef(false);
  const changed = () => {
    void reload();
    if (!codesShown.current) onChange?.();
  };
  const showCodes = (c?: string[] | null) => {
    if (c && c.length) {
      codesShown.current = true;
      setCodes(c);
    }
  };
  const closeCodes = () => {
    setCodes(null);
    codesShown.current = false;
    onChange?.();
  };

  async function addPasskey(name: string) {
    setNaming(null);
    setAdding(true);
    try {
      const r = await registerWith<{ passkey: PasskeyInfo; needsUnlock: boolean; recoveryCodes: string[] | null }>(
        '/api/app/me/passkeys/begin',
        '/api/app/me/passkeys/finish',
        { name },
      );
      let passwordless = r.passkey.passwordless;
      if (r.needsUnlock) {
        // The passkey supports PRF but only returns it on sign-in: one more touch.
        try {
          const u = await assertWith<{ passwordless: boolean }>(`/api/app/me/passkeys/${r.passkey.id}/unlock/begin`, `/api/app/me/passkeys/${r.passkey.id}/unlock/finish`);
          passwordless = u.passwordless;
        } catch {
          /* stays a second factor; can be retried from the list */
        }
      }
      notifyOk(passwordless ? 'Passkey added. You can now sign in without a password.' : 'Passkey added as a second factor.');
      showCodes(r.recoveryCodes);
      changed();
    } catch (e) {
      notifyErr(e);
    } finally {
      setAdding(false);
    }
  }

  if (!data) return <LoadState loading={loading} error={error} empty />;

  return (
    <Stack gap="lg">
      {/* Passkeys */}
      <Stack gap="xs">
        <Group justify="space-between">
          <Group gap="xs">
            <IconFingerprint size={20} />
            <Title order={4}>Passkeys</Title>
          </Group>
          {passkeysSupported() && (
            <Button size="xs" leftSection={<IconPlus size={14} />} onClick={() => setNaming(defaultPasskeyName())} loading={adding}>
              Add passkey
            </Button>
          )}
        </Group>
        <Text size="sm" c="dimmed">
          Sign in with your fingerprint, face, device PIN or a security key. Passkeys that support the PRF extension (most current browsers and password managers)
          also unlock your saved server credentials, so you don't need your password. Others work as a second factor.
        </Text>
        {!passkeysSupported() && <Alert color="yellow">This browser does not support passkeys, or the page is not served over HTTPS.</Alert>}
        {data.passkeys.map((pk) => (
          <PasskeyRow key={pk.id} pk={pk} onChanged={changed} onRemove={() => setPrompt({ kind: 'passkey', pk })} />
        ))}
      </Stack>

      {/* Authenticator app */}
      <Stack gap="xs">
        <Group justify="space-between">
          <Group gap="xs">
            <IconDeviceMobile size={20} />
            <Title order={4}>Authenticator app</Title>
            {data.totp && (
              <Badge color="teal" variant="light">
                on
              </Badge>
            )}
          </Group>
          {data.totp ? (
            <Button size="xs" variant="default" color="red" onClick={() => setPrompt({ kind: 'totp' })}>
              Remove
            </Button>
          ) : (
            <Button size="xs" leftSection={<IconPlus size={14} />} onClick={() => setTotpOpen(true)}>
              Set up
            </Button>
          )}
        </Group>
        <Text size="sm" c="dimmed">
          After your password, enter a 6-digit code from an app on your phone.
        </Text>
      </Stack>

      {/* Recovery codes */}
      {(data.totp || data.passkeys.length > 0) && (
        <Stack gap="xs">
          <Group justify="space-between">
            <Group gap="xs">
              <IconKey size={20} />
              <Title order={4}>Recovery codes</Title>
              <Badge color={data.recoveryRemaining > 2 ? 'gray' : 'orange'} variant="light">
                {data.recoveryRemaining} left
              </Badge>
            </Group>
            <Button size="xs" variant="default" onClick={() => setPrompt({ kind: 'recovery' })}>
              Generate new codes
            </Button>
          </Group>
          <Text size="sm" c="dimmed">
            One-time codes for when you lose your phone or passkey. Generating new codes invalidates the old ones.
          </Text>
        </Stack>
      )}

      {data.requireMfa && (
        <Alert color="blue" variant="light" icon={<IconShieldCheck size={18} />}>
          Two-factor authentication is required on this server. You can't remove your last method.
        </Alert>
      )}

      <TotpSetupModal
        opened={totpOpen}
        onClose={() => setTotpOpen(false)}
        onDone={(c) => {
          setTotpOpen(false);
          showCodes(c);
          changed();
        }}
      />
      <RecoveryCodesModal codes={codes} onClose={closeCodes} />
      <Modal opened={naming !== null} onClose={() => setNaming(null)} title="Add a passkey">
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void addPasskey(naming ?? '');
          }}
        >
          <Stack>
            <TextInput
              label="Name"
              description="So you can recognise it later, e.g. 'iPhone' or 'YubiKey'."
              value={naming ?? ''}
              onChange={(e) => setNaming(e.currentTarget.value)}
              maxLength={64}
              data-autofocus
            />
            <Text size="xs" c="dimmed">
              Your browser will ask you to create the passkey. If it asks a second time, confirm again: that enables passwordless sign-in.
            </Text>
            <Group justify="flex-end">
              <Button variant="default" onClick={() => setNaming(null)}>
                Cancel
              </Button>
              <Button type="submit" leftSection={<IconFingerprint size={16} />}>
                Continue
              </Button>
            </Group>
          </Stack>
        </form>
      </Modal>
      <PasswordPrompt
        opened={!!prompt}
        onClose={() => setPrompt(null)}
        title={prompt?.kind === 'totp' ? 'Remove authenticator app' : prompt?.kind === 'recovery' ? 'Generate new recovery codes' : `Remove passkey`}
        confirm={prompt?.kind === 'recovery' ? 'Generate' : 'Remove'}
        message={
          prompt?.kind === 'totp'
            ? 'Codes from your authenticator app will no longer be accepted.'
            : prompt?.kind === 'recovery'
              ? 'Your current recovery codes stop working.'
              : prompt?.kind === 'passkey'
                ? `"${prompt.pk.name}" can no longer be used to sign in. Also remove it from your device or password manager.`
                : ''
        }
        onConfirm={async (password) => {
          if (!prompt) return false;
          if (prompt.kind === 'recovery') {
            try {
              const r = await api.post<{ recoveryCodes: string[] }>('/api/app/me/recovery', { password });
              showCodes(r.recoveryCodes);
              changed();
              return true;
            } catch (e) {
              notifyErr(e);
              return false;
            }
          }
          const url = prompt.kind === 'totp' ? '/api/app/me/totp' : `/api/app/me/passkeys/${prompt.pk.id}`;
          const okay = await act(() => api.del(url, { password }), prompt.kind === 'totp' ? 'Authenticator app removed' : 'Passkey removed');
          if (okay) changed();
          return okay;
        }}
      />
    </Stack>
  );
}
