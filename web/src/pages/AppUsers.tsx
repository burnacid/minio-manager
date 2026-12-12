import { useState } from 'react';
import { ActionIcon, Alert, Badge, Button, Checkbox, Group, Modal, Paper, PasswordInput, Stack, Switch, Table, Text, TextInput, Tooltip } from '@mantine/core';
import { IconKey, IconPlus, IconRefresh, IconShieldOff, IconTrash } from '@tabler/icons-react';
import { api, type AppUser } from '../api';
import { useApp } from '../auth';
import { PageHeader } from '../components/common';
import { act, confirmDanger, formatDate, LoadState, randomSecret, useLoad } from '../util';

function PasswordField({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  return (
    <PasswordInput
      label="Password"
      description="At least 10 characters. Share it with the user in a safe way."
      value={value}
      onChange={(e) => onChange(e.currentTarget.value)}
      required
      autoComplete="new-password"
      rightSectionWidth={64}
      rightSection={
        <Group gap={0} wrap="nowrap">
          <Tooltip label="Generate">
            <ActionIcon variant="subtle" size="sm" onClick={() => onChange(randomSecret(20))} aria-label="Generate password">
              <IconRefresh size={14} />
            </ActionIcon>
          </Tooltip>
        </Group>
      }
    />
  );
}

export default function AppUsers() {
  const { app } = useApp();
  const { data, error, loading, reload } = useLoad(() => api.get<AppUser[]>('/api/app/users'));
  const settings = useLoad(() => api.get<{ requireMfa: boolean }>('/api/app/settings'));
  const [creating, setCreating] = useState(false);
  const [resetting, setResetting] = useState<AppUser | null>(null);

  return (
    <>
      <PageHeader title="App users">
        <Button leftSection={<IconPlus size={16} />} onClick={() => setCreating(true)}>
          Add app user
        </Button>
      </PageHeader>
      <Text size="sm" c="dimmed" mb="md">
        Accounts for MinIO Manager itself. Every account has its own private list of servers; administrators can manage accounts but cannot see other users'
        servers or credentials.
      </Text>
      {settings.data && (
        <Paper withBorder p="md" mb="md">
          <Switch
            label="Require two-factor authentication for all app users"
            description="Users without a passkey or authenticator app must set one up at their next sign-in before they can do anything else."
            checked={settings.data.requireMfa}
            onChange={(e) => {
              const v = e.currentTarget.checked;
              void act(() => api.put('/api/app/settings', { requireMfa: v }), v ? 'Two-factor authentication is now required' : 'Two-factor authentication is now optional').then(() =>
                settings.reload(),
              );
            }}
          />
        </Paper>
      )}
      <LoadState loading={loading} error={error} empty={!data} />
      {data && (
        <Table.ScrollContainer minWidth={600}>
          <Table striped verticalSpacing="sm">
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Username</Table.Th>
                <Table.Th>Administrator</Table.Th>
                <Table.Th>2FA</Table.Th>
                <Table.Th>Servers</Table.Th>
                <Table.Th>Created</Table.Th>
                <Table.Th w={120} />
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {data.map((u) => {
                const self = u.id === app.id;
                return (
                  <Table.Tr key={u.id}>
                    <Table.Td>
                      <Text fw={500}>
                        {u.username}{' '}
                        {self && (
                          <Badge size="xs" variant="light">
                            you
                          </Badge>
                        )}
                      </Text>
                    </Table.Td>
                    <Table.Td>
                      <Switch
                        checked={u.isAdmin}
                        disabled={self}
                        onChange={(e) => {
                          const v = e.currentTarget.checked;
                          void act(() => api.put(`/api/app/users/${u.id}`, { isAdmin: v }), v ? `${u.username} is now an administrator` : `${u.username} is no longer an administrator`).then(
                            () => reload(),
                          );
                        }}
                        aria-label="Administrator"
                      />
                    </Table.Td>
                    <Table.Td>
                      <Badge variant="light" color={u.mfa ? 'teal' : 'gray'}>
                        {u.mfa ? 'on' : 'off'}
                      </Badge>
                    </Table.Td>
                    <Table.Td>{u.servers}</Table.Td>
                    <Table.Td>{formatDate(u.createdAt)}</Table.Td>
                    <Table.Td>
                      {!self && (
                        <Group gap={4} justify="flex-end" wrap="nowrap">
                          {u.mfa && (
                            <Tooltip label="Reset two-factor authentication">
                              <ActionIcon
                                variant="subtle"
                                color="orange"
                                aria-label="Reset two-factor authentication"
                                onClick={() =>
                                  confirmDanger({
                                    title: `Reset two-factor authentication of ${u.username}?`,
                                    message: `All passkeys, the authenticator app and recovery codes of ${u.username} are removed. They can then sign in with only their password (and must set up 2FA again if it is required). Use this when they lost their phone or keys.`,
                                    confirm: 'Reset 2FA',
                                    onConfirm: () =>
                                      act(() => api.del(`/api/app/users/${u.id}/mfa`), 'Two-factor authentication reset').then((okay) => {
                                        if (okay) void reload();
                                      }),
                                  })
                                }
                              >
                                <IconShieldOff size={16} />
                              </ActionIcon>
                            </Tooltip>
                          )}
                          <Tooltip label="Reset password">
                            <ActionIcon variant="subtle" onClick={() => setResetting(u)} aria-label="Reset password">
                              <IconKey size={16} />
                            </ActionIcon>
                          </Tooltip>
                          <Tooltip label="Delete">
                            <ActionIcon
                              variant="subtle"
                              color="red"
                              aria-label="Delete"
                              onClick={() =>
                                confirmDanger({
                                  title: `Delete app user ${u.username}?`,
                                  message: `The account and its ${u.servers} saved server connection(s) are removed from MinIO Manager. Nothing on the MinIO servers is changed.`,
                                  onConfirm: () =>
                                    act(() => api.del(`/api/app/users/${u.id}`), 'App user deleted').then((okay) => {
                                      if (okay) void reload();
                                    }),
                                })
                              }
                            >
                              <IconTrash size={16} />
                            </ActionIcon>
                          </Tooltip>
                        </Group>
                      )}
                    </Table.Td>
                  </Table.Tr>
                );
              })}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      )}
      <CreateModal opened={creating} onClose={() => setCreating(false)} onDone={() => void reload()} />
      <ResetModal user={resetting} onClose={() => setResetting(null)} onDone={() => void reload()} />
    </>
  );
}

function CreateModal({ opened, onClose, onDone }: { opened: boolean; onClose: () => void; onDone: () => void }) {
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [isAdmin, setIsAdmin] = useState(false);
  const [busy, setBusy] = useState(false);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    const okay = await act(() => api.post('/api/app/users', { username, password, isAdmin }), `App user ${username} created`);
    setBusy(false);
    if (okay) {
      setUsername('');
      setPassword('');
      setIsAdmin(false);
      onClose();
      onDone();
    }
  }

  return (
    <Modal opened={opened} onClose={onClose} title="Add app user">
      <form onSubmit={submit}>
        <Stack>
          <TextInput label="Username" value={username} onChange={(e) => setUsername(e.currentTarget.value)} required data-autofocus autoComplete="off" />
          <PasswordField value={password} onChange={setPassword} />
          <Checkbox label="Administrator (can manage app users)" checked={isAdmin} onChange={(e) => setIsAdmin(e.currentTarget.checked)} />
          <Group justify="flex-end">
            <Button variant="default" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" loading={busy}>
              Create
            </Button>
          </Group>
        </Stack>
      </form>
    </Modal>
  );
}

function ResetModal({ user, onClose, onDone }: { user: AppUser | null; onClose: () => void; onDone: () => void }) {
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!user) return;
    setBusy(true);
    const okay = await act(() => api.put(`/api/app/users/${user.id}/password`, { password }), `Password of ${user.username} reset`);
    setBusy(false);
    if (okay) {
      setPassword('');
      onClose();
      onDone();
    }
  }

  return (
    <Modal opened={!!user} onClose={onClose} title={`Reset password of ${user?.username ?? ''}`}>
      <form onSubmit={submit}>
        <Stack>
          <Alert color="orange" variant="light">
            Saved secret keys are encrypted with the user's own password, so they cannot be kept. After the reset, {user?.username} keeps their{' '}
            {user?.servers ?? 0} server(s) but has to enter each secret key again. Their passkeys, authenticator app and recovery codes are removed too, and
            they are logged out everywhere.
          </Alert>
          <PasswordField value={password} onChange={setPassword} />
          <Group justify="flex-end">
            <Button variant="default" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" color="orange" loading={busy}>
              Reset password
            </Button>
          </Group>
        </Stack>
      </form>
    </Modal>
  );
}
