import { useMemo, useState } from 'react';
import { Link, useNavigate } from '../nav';
import { ActionIcon, Anchor, Badge, Button, Group, Menu, Modal, PasswordInput, Stack, Table, Text, TextInput } from '@mantine/core';
import { IconDots, IconPlus, IconRefresh, IconTrash, IconUserCheck, IconUserOff } from '@tabler/icons-react';
import { api, enc, type User } from '../api';
import { act, confirmDanger, LoadState, randomSecret, StatusBadge, useLoad } from '../util';
import { GroupPicker, PageHeader, PolicyPicker, SearchBox } from '../components/common';

export default function Users() {
  const { data, error, loading, reload } = useLoad(() => api.get<User[]>('/api/users'));
  const [q, setQ] = useState('');
  const [creating, setCreating] = useState(false);
  const navigate = useNavigate();

  const rows = useMemo(
    () => (data ?? []).filter((u) => !q || u.name.toLowerCase().includes(q.toLowerCase()) || u.policies.some((p) => p.includes(q))),
    [data, q],
  );

  const toggle = (u: User) =>
    act(() => api.put(`/api/users/${enc(u.name)}/status`, { enabled: u.status !== 'enabled' }), `User ${u.status === 'enabled' ? 'disabled' : 'enabled'}`).then(
      (okay) => { if (okay) void reload(); },
    );

  const remove = (u: User) =>
    confirmDanger({
      title: 'Delete user',
      message: (
        <>
          Delete user <b>{u.name}</b>? Their access keys are deleted too. This cannot be undone.
        </>
      ),
      onConfirm: () => act(() => api.del(`/api/users/${enc(u.name)}`), 'User deleted').then((okay) => { if (okay) void reload(); }),
    });

  return (
    <>
      <PageHeader title="Users">
        <SearchBox value={q} onChange={setQ} placeholder="Search users or policies" />
        <ActionIcon variant="default" size="lg" onClick={reload} loading={loading} aria-label="Refresh">
          <IconRefresh size={18} />
        </ActionIcon>
        <Button leftSection={<IconPlus size={16} />} onClick={() => setCreating(true)}>
          Create user
        </Button>
      </PageHeader>
      <LoadState loading={loading} error={error} empty={!data} />
      {data && (
        <Table.ScrollContainer minWidth={700}>
          <Table highlightOnHover verticalSpacing="sm">
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Access key</Table.Th>
                <Table.Th>Status</Table.Th>
                <Table.Th>Policies</Table.Th>
                <Table.Th>Groups</Table.Th>
                <Table.Th w={50} />
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {rows.map((u) => (
                <Table.Tr key={u.name}>
                  <Table.Td>
                    <Anchor component={Link} to={`/users/${enc(u.name)}`} fw={500}>
                      {u.name}
                    </Anchor>
                  </Table.Td>
                  <Table.Td>
                    <StatusBadge enabled={u.status === 'enabled'} />
                  </Table.Td>
                  <Table.Td>
                    <Group gap={4}>
                      {u.policies.map((p) => (
                        <Badge key={p} variant="outline" color="blue" component={Link} to={`/policies/${enc(p)}`} style={{ cursor: 'pointer' }}>
                          {p}
                        </Badge>
                      ))}
                    </Group>
                  </Table.Td>
                  <Table.Td>
                    <Group gap={4}>
                      {u.groups.map((g) => (
                        <Badge key={g} variant="light" color="grape" component={Link} to={`/groups/${enc(g)}`} style={{ cursor: 'pointer' }}>
                          {g}
                        </Badge>
                      ))}
                    </Group>
                  </Table.Td>
                  <Table.Td>
                    <Menu position="bottom-end" withinPortal>
                      <Menu.Target>
                        <ActionIcon variant="subtle" color="gray" aria-label="Actions">
                          <IconDots size={16} />
                        </ActionIcon>
                      </Menu.Target>
                      <Menu.Dropdown>
                        <Menu.Item leftSection={u.status === 'enabled' ? <IconUserOff size={14} /> : <IconUserCheck size={14} />} onClick={() => toggle(u)}>
                          {u.status === 'enabled' ? 'Disable' : 'Enable'}
                        </Menu.Item>
                        <Menu.Item leftSection={<IconTrash size={14} />} color="red" onClick={() => remove(u)}>
                          Delete
                        </Menu.Item>
                      </Menu.Dropdown>
                    </Menu>
                  </Table.Td>
                </Table.Tr>
              ))}
              {rows.length === 0 && (
                <Table.Tr>
                  <Table.Td colSpan={5}>
                    <Text c="dimmed" ta="center" py="md">
                      No users found
                    </Text>
                  </Table.Td>
                </Table.Tr>
              )}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      )}
      <CreateUserModal
        opened={creating}
        onClose={() => setCreating(false)}
        onCreated={(name) => {
          setCreating(false);
          navigate(`/users/${enc(name)}`);
        }}
      />
    </>
  );
}

function CreateUserModal({ opened, onClose, onCreated }: { opened: boolean; onClose: () => void; onCreated: (name: string) => void }) {
  const [accessKey, setAccessKey] = useState('');
  const [secretKey, setSecretKey] = useState('');
  const [policies, setPolicies] = useState<string[]>([]);
  const [groups, setGroups] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    const okay = await act(() => api.post('/api/users', { accessKey, secretKey, policies, groups }), 'User created');
    setBusy(false);
    if (okay) {
      const name = accessKey.trim();
      setAccessKey('');
      setSecretKey('');
      setPolicies([]);
      setGroups([]);
      onCreated(name);
    }
  }

  return (
    <Modal opened={opened} onClose={onClose} title="Create user" size="lg">
      <form onSubmit={submit}>
        <Stack>
          <TextInput label="Access key (username)" value={accessKey} onChange={(e) => setAccessKey(e.currentTarget.value)} required minLength={3} data-autofocus />
          <PasswordInput
            label="Secret key (password)"
            description="At least 8 characters"
            value={secretKey}
            onChange={(e) => setSecretKey(e.currentTarget.value)}
            required
            minLength={8}
            rightSectionWidth={90}
            autoComplete="new-password"
          />
          <Group justify="flex-end" mt={-8}>
            <Button variant="subtle" size="compact-xs" onClick={() => setSecretKey(randomSecret())}>
              Generate a secret
            </Button>
          </Group>
          <PolicyPicker label="Policies" value={policies} onChange={setPolicies} />
          <GroupPicker label="Groups" value={groups} onChange={setGroups} description="Existing groups" />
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
