import { useEffect, useMemo, useState } from 'react';
import { Link } from '../nav';
import {
  ActionIcon,
  Anchor,
  Badge,
  Button,
  Checkbox,
  Code,
  Group,
  JsonInput,
  Menu,
  Modal,
  PasswordInput,
  Select,
  Stack,
  Switch,
  Table,
  Text,
  TextInput,
  Textarea,
  Tooltip,
} from '@mantine/core';
import { IconDots, IconEdit, IconKey, IconPlayerPause, IconPlayerPlay, IconPlus, IconTrash } from '@tabler/icons-react';
import { api, enc, type AccessKey, type User } from '../api';
import { useAuth } from '../auth';
import { act, confirmDanger, formatDate, LoadState, useLoad } from '../util';
import { CredentialsModal, SearchBox } from './common';

function toLocalInput(iso?: string) {
  if (!iso) return '';
  const d = new Date(iso);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function maxExpiry() {
  return toLocalInput(new Date(Date.now() + 364 * 86400_000).toISOString());
}

function expiryBadge(k: AccessKey) {
  if (!k.expiration) return <Text size="sm" c="dimmed">never</Text>;
  const expired = new Date(k.expiration).getTime() < Date.now();
  return (
    <Text size="sm" c={expired ? 'red' : undefined}>
      {expired ? 'expired ' : ''}
      {formatDate(k.expiration)}
    </Text>
  );
}

/** Lists access keys; with `user` set, only that user's keys. */
export function AccessKeysTable({ user, showSearch }: { user?: string; showSearch?: boolean }) {
  const url = user ? `/api/accesskeys?user=${enc(user)}` : '/api/accesskeys';
  const { data, error, loading, reload } = useLoad(() => api.get<AccessKey[]>(url), [url]);
  const canSeeUsers = useAuth().me.permissions.users;
  const [q, setQ] = useState('');
  const [creating, setCreating] = useState(false);
  const [editing, setEditing] = useState<AccessKey | null>(null);
  const [created, setCreated] = useState<{ accessKey: string; secretKey: string } | null>(null);

  const rows = useMemo(() => {
    const s = q.toLowerCase();
    return (data ?? []).filter(
      (k) => !s || k.accessKey.toLowerCase().includes(s) || k.parentUser.toLowerCase().includes(s) || (k.name ?? '').toLowerCase().includes(s),
    );
  }, [data, q]);

  const toggle = (k: AccessKey) =>
    act(() => api.put(`/api/accesskeys/${enc(k.accessKey)}`, { enabled: k.status !== 'on' }), `Access key ${k.status === 'on' ? 'disabled' : 'enabled'}`).then(
      (okay) => { if (okay) void reload(); },
    );

  const remove = (k: AccessKey) =>
    confirmDanger({
      title: 'Delete access key',
      message: (
        <>
          Delete access key <b>{k.accessKey}</b>? Applications using it will lose access immediately.
        </>
      ),
      onConfirm: () => act(() => api.del(`/api/accesskeys/${enc(k.accessKey)}`), 'Access key deleted').then((okay) => { if (okay) void reload(); }),
    });

  return (
    <>
      <Group justify="space-between" mb="sm">
        {showSearch ? <SearchBox value={q} onChange={setQ} placeholder="Search keys, users, names" /> : <span />}
        <Button leftSection={<IconPlus size={16} />} onClick={() => setCreating(true)}>
          Create access key
        </Button>
      </Group>
      <LoadState loading={loading} error={error} empty={!data} />
      {data && (
        <Table.ScrollContainer minWidth={800}>
          <Table highlightOnHover verticalSpacing="sm">
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Access key</Table.Th>
                {!user && <Table.Th>User</Table.Th>}
                <Table.Th>Name</Table.Th>
                <Table.Th>Status</Table.Th>
                <Table.Th>Policy</Table.Th>
                <Table.Th>Expires</Table.Th>
                <Table.Th w={50} />
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {rows.map((k) => (
                <Table.Tr key={k.accessKey}>
                  <Table.Td>
                    <Code>{k.accessKey}</Code>
                  </Table.Td>
                  {!user && (
                    <Table.Td>
                      {canSeeUsers ? (
                        <Anchor component={Link} to={`/users/${enc(k.parentUser)}`} size="sm">
                          {k.parentUser}
                        </Anchor>
                      ) : (
                        <Text size="sm">{k.parentUser}</Text>
                      )}
                    </Table.Td>
                  )}
                  <Table.Td>
                    <Text size="sm">{k.name || '–'}</Text>
                    {k.description && (
                      <Text size="xs" c="dimmed" lineClamp={1}>
                        {k.description}
                      </Text>
                    )}
                  </Table.Td>
                  <Table.Td>
                    <Badge color={k.status === 'on' ? 'teal' : 'gray'} variant="light">
                      {k.status === 'on' ? 'enabled' : 'disabled'}
                    </Badge>
                  </Table.Td>
                  <Table.Td>
                    <Tooltip label={k.impliedPolicy ? "Uses the parent user's permissions" : 'Restricted by its own policy'}>
                      <Badge variant="outline" color={k.impliedPolicy ? 'gray' : 'orange'}>
                        {k.impliedPolicy ? 'inherited' : 'restricted'}
                      </Badge>
                    </Tooltip>
                  </Table.Td>
                  <Table.Td>{expiryBadge(k)}</Table.Td>
                  <Table.Td>
                    <Menu position="bottom-end" withinPortal>
                      <Menu.Target>
                        <ActionIcon variant="subtle" color="gray" aria-label="Actions">
                          <IconDots size={16} />
                        </ActionIcon>
                      </Menu.Target>
                      <Menu.Dropdown>
                        <Menu.Item leftSection={<IconEdit size={14} />} onClick={() => setEditing(k)}>
                          Edit
                        </Menu.Item>
                        <Menu.Item leftSection={k.status === 'on' ? <IconPlayerPause size={14} /> : <IconPlayerPlay size={14} />} onClick={() => toggle(k)}>
                          {k.status === 'on' ? 'Disable' : 'Enable'}
                        </Menu.Item>
                        <Menu.Item leftSection={<IconTrash size={14} />} color="red" onClick={() => remove(k)}>
                          Delete
                        </Menu.Item>
                      </Menu.Dropdown>
                    </Menu>
                  </Table.Td>
                </Table.Tr>
              ))}
              {rows.length === 0 && (
                <Table.Tr>
                  <Table.Td colSpan={7}>
                    <Text c="dimmed" ta="center" py="md">
                      No access keys
                    </Text>
                  </Table.Td>
                </Table.Tr>
              )}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      )}
      <CreateAccessKeyModal
        opened={creating}
        fixedUser={user}
        onClose={() => setCreating(false)}
        onCreated={(c) => {
          setCreating(false);
          setCreated(c);
          reload();
        }}
      />
      <EditAccessKeyModal
        accessKey={editing}
        onClose={() => setEditing(null)}
        onSaved={() => {
          setEditing(null);
          reload();
        }}
      />
      <CredentialsModal creds={created} onClose={() => setCreated(null)} />
    </>
  );
}

function CreateAccessKeyModal({
  opened,
  fixedUser,
  onClose,
  onCreated,
}: {
  opened: boolean;
  fixedUser?: string;
  onClose: () => void;
  onCreated: (c: { accessKey: string; secretKey: string }) => void;
}) {
  const { me } = useAuth();
  const [users, setUsers] = useState<string[]>([]);
  const [target, setTarget] = useState<string>(fixedUser ?? me.accessKey);
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [expires, setExpires] = useState('');
  const [restrict, setRestrict] = useState(false);
  const [policy, setPolicy] = useState('');
  const [custom, setCustom] = useState(false);
  const [accessKey, setAccessKey] = useState('');
  const [secretKey, setSecretKey] = useState('');
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!opened) return;
    setTarget(fixedUser ?? me.accessKey);
    if (!fixedUser)
      api
        .get<User[]>('/api/users')
        .then((u) => setUsers(u.map((x) => x.name)))
        .catch(() => setUsers([]));
  }, [opened, fixedUser, me.accessKey]);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    let result: { accessKey: string; secretKey: string } | null = null;
    const okay = await act(async () => {
      result = await api.post('/api/accesskeys', {
        targetUser: target,
        name,
        description,
        expiration: expires ? new Date(expires).toISOString() : null,
        policy: restrict ? policy : '',
        accessKey: custom ? accessKey : '',
        secretKey: custom ? secretKey : '',
      });
    });
    setBusy(false);
    if (okay && result) {
      setName('');
      setDescription('');
      setExpires('');
      setRestrict(false);
      setPolicy('');
      setCustom(false);
      setAccessKey('');
      setSecretKey('');
      onCreated(result);
    }
  }

  const userOptions = Array.from(new Set([me.accessKey, ...users]));

  return (
    <Modal opened={opened} onClose={onClose} title="Create access key" size="lg">
      <form onSubmit={submit}>
        <Stack>
          {fixedUser ? (
            <TextInput label="For user" value={fixedUser} readOnly />
          ) : (
            <Select label="For user" data={userOptions} value={target} onChange={(v) => setTarget(v ?? me.accessKey)} searchable allowDeselect={false} />
          )}
          <TextInput label="Name" description="Optional. Letters, digits, - and _ (max 32)" value={name} onChange={(e) => setName(e.currentTarget.value)} maxLength={32} />
          <Textarea label="Description" value={description} onChange={(e) => setDescription(e.currentTarget.value)} maxLength={256} autosize minRows={1} />
          <TextInput
            type="datetime-local"
            label="Expires"
            description="Leave empty for no expiry. MinIO allows at most 365 days ahead."
            value={expires}
            onChange={(e) => setExpires(e.currentTarget.value)}
            min={toLocalInput(new Date().toISOString())}
            max={maxExpiry()}
          />
          <Switch label="Restrict with a policy (otherwise it inherits the user's permissions)" checked={restrict} onChange={(e) => setRestrict(e.currentTarget.checked)} />
          {restrict && (
            <JsonInput
              label="Restricting policy"
              description="Can only narrow the user's permissions, never widen them"
              placeholder={'{\n  "Version": "2012-10-17",\n  "Statement": [ ... ]\n}'}
              value={policy}
              onChange={setPolicy}
              validationError="Invalid JSON"
              formatOnBlur
              autosize
              minRows={6}
              maxRows={16}
            />
          )}
          <Checkbox label="Choose my own access key and secret" checked={custom} onChange={(e) => setCustom(e.currentTarget.checked)} />
          {custom && (
            <Group grow>
              <TextInput label="Access key" value={accessKey} onChange={(e) => setAccessKey(e.currentTarget.value)} required minLength={3} />
              <PasswordInput label="Secret key" value={secretKey} onChange={(e) => setSecretKey(e.currentTarget.value)} required minLength={8} />
            </Group>
          )}
          <Group justify="flex-end">
            <Button variant="default" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" loading={busy} leftSection={<IconKey size={16} />}>
              Create
            </Button>
          </Group>
        </Stack>
      </form>
    </Modal>
  );
}

function EditAccessKeyModal({ accessKey, onClose, onSaved }: { accessKey: AccessKey | null; onClose: () => void; onSaved: () => void }) {
  const [info, setInfo] = useState<AccessKey | null>(null);
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [expires, setExpires] = useState('');
  const [policy, setPolicy] = useState('');
  const [busy, setBusy] = useState(false);
  const [loadErr, setLoadErr] = useState<string | null>(null);

  useEffect(() => {
    if (!accessKey) return;
    setInfo(null);
    setLoadErr(null);
    api
      .get<AccessKey>(`/api/accesskeys/${enc(accessKey.accessKey)}`)
      .then((i) => {
        setInfo(i);
        setName(i.name ?? '');
        setDescription(i.description ?? '');
        setExpires(toLocalInput(i.expiration));
        let p = '';
        if (!i.impliedPolicy && i.policy) {
          try {
            p = JSON.stringify(JSON.parse(i.policy), null, 2);
          } catch {
            p = i.policy;
          }
        }
        setPolicy(p);
      })
      .catch((e) => setLoadErr((e as Error).message));
  }, [accessKey]);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!accessKey) return;
    setBusy(true);
    const okay = await act(
      () =>
        api.put(`/api/accesskeys/${enc(accessKey.accessKey)}`, {
          name,
          description,
          expiration: expires ? new Date(expires).toISOString() : null,
          noExpiration: !expires,
          policy,
        }),
      'Access key updated',
    );
    setBusy(false);
    if (okay) onSaved();
  }

  return (
    <Modal opened={!!accessKey} onClose={onClose} title={`Edit access key ${accessKey?.accessKey ?? ''}`} size="lg">
      {loadErr && <Text c="red">{loadErr}</Text>}
      {info && (
        <form onSubmit={submit}>
          <Stack>
            <TextInput label="User" value={info.parentUser} readOnly />
            <TextInput label="Name" value={name} onChange={(e) => setName(e.currentTarget.value)} maxLength={32} />
            <Textarea label="Description" value={description} onChange={(e) => setDescription(e.currentTarget.value)} maxLength={256} autosize minRows={1} />
            <TextInput type="datetime-local" label="Expires" description="Clear for no expiry. At most 365 days ahead." value={expires} onChange={(e) => setExpires(e.currentTarget.value)} max={maxExpiry()} />
            <JsonInput
              label="Restricting policy"
              description="Leave empty so the key inherits the user's permissions"
              value={policy}
              onChange={setPolicy}
              validationError="Invalid JSON"
              formatOnBlur
              autosize
              minRows={4}
              maxRows={16}
            />
            <Group justify="flex-end">
              <Button variant="default" onClick={onClose}>
                Cancel
              </Button>
              <Button type="submit" loading={busy}>
                Save
              </Button>
            </Group>
          </Stack>
        </form>
      )}
    </Modal>
  );
}
