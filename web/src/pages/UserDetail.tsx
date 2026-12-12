import { useEffect, useState } from 'react';
import { useParams } from 'react-router-dom';
import { useNavigate } from '../nav';
import { Button, Card, Group, Modal, PasswordInput, SimpleGrid, Stack, Switch, Text, Title } from '@mantine/core';
import { IconLock, IconTrash } from '@tabler/icons-react';
import { api, enc, type User } from '../api';
import { act, confirmDanger, formatDate, LoadState, randomSecret, useLoad } from '../util';
import { GroupPicker, PageHeader, PolicyPicker } from '../components/common';
import { AccessKeysTable } from '../components/AccessKeysTable';

function sameSet(a: string[], b: string[]) {
  return a.length === b.length && a.every((x) => b.includes(x));
}

export default function UserDetail() {
  const name = useParams().name!;
  const navigate = useNavigate();
  const { data: user, error, loading, reload } = useLoad(() => api.get<User>(`/api/users/${enc(name)}`), [name]);
  const [policies, setPolicies] = useState<string[]>([]);
  const [groups, setGroups] = useState<string[]>([]);
  const [secretOpen, setSecretOpen] = useState(false);

  useEffect(() => {
    if (user) {
      setPolicies(user.policies);
      setGroups(user.groups);
    }
  }, [user]);

  const base = `/api/users/${enc(name)}`;

  return (
    <>
      <PageHeader title={name} crumbs={[{ label: 'Users', to: '/users' }]}>
        <Button variant="default" leftSection={<IconLock size={16} />} onClick={() => setSecretOpen(true)}>
          Change secret
        </Button>
        <Button
          color="red"
          variant="light"
          leftSection={<IconTrash size={16} />}
          onClick={() =>
            confirmDanger({
              title: 'Delete user',
              message: (
                <>
                  Delete user <b>{name}</b> and their access keys? This cannot be undone.
                </>
              ),
              onConfirm: () => act(() => api.del(base), 'User deleted').then((okay) => okay && navigate('/users')),
            })
          }
        >
          Delete
        </Button>
      </PageHeader>
      <LoadState loading={loading} error={error} empty={!user} />
      {user && (
        <Stack>
          <SimpleGrid cols={{ base: 1, md: 3 }}>
            <Card withBorder>
              <Title order={5} mb="sm">
                Account
              </Title>
              <Switch
                label={user.status === 'enabled' ? 'Enabled' : 'Disabled'}
                checked={user.status === 'enabled'}
                onChange={(e) => act(() => api.put(`${base}/status`, { enabled: e.currentTarget.checked }), 'Status updated').then(reload)}
              />
              <Text size="xs" c="dimmed" mt="sm">
                Last updated: {formatDate(user.updatedAt)}
              </Text>
            </Card>
            <Card withBorder>
              <Title order={5} mb="sm">
                Policies
              </Title>
              <PolicyPicker value={policies} onChange={setPolicies} />
              <Group justify="flex-end" mt="sm">
                <Button
                  size="xs"
                  disabled={sameSet(policies, user.policies)}
                  onClick={() => act(() => api.put(`${base}/policies`, { policies }), 'Policies updated').then(reload)}
                >
                  Save policies
                </Button>
              </Group>
              <Text size="xs" c="dimmed" mt="xs">
                Users also get the policies of their groups.
              </Text>
            </Card>
            <Card withBorder>
              <Title order={5} mb="sm">
                Groups
              </Title>
              <GroupPicker value={groups} onChange={setGroups} />
              <Group justify="flex-end" mt="sm">
                <Button size="xs" disabled={sameSet(groups, user.groups)} onClick={() => act(() => api.put(`${base}/groups`, { groups }), 'Groups updated').then(reload)}>
                  Save groups
                </Button>
              </Group>
            </Card>
          </SimpleGrid>
          <Card withBorder>
            <Title order={4} mb="sm">
              Access keys
            </Title>
            <AccessKeysTable user={name} />
          </Card>
        </Stack>
      )}
      <ChangeSecretModal opened={secretOpen} onClose={() => setSecretOpen(false)} name={name} />
    </>
  );
}

function ChangeSecretModal({ opened, onClose, name }: { opened: boolean; onClose: () => void; name: string }) {
  const [secret, setSecret] = useState('');
  const [busy, setBusy] = useState(false);
  return (
    <Modal opened={opened} onClose={onClose} title={`Change secret key for ${name}`}>
      <form
        onSubmit={async (e) => {
          e.preventDefault();
          setBusy(true);
          const okay = await act(() => api.put(`/api/users/${enc(name)}/secret`, { secretKey: secret }), 'Secret key changed');
          setBusy(false);
          if (okay) {
            setSecret('');
            onClose();
          }
        }}
      >
        <Stack>
          <PasswordInput label="New secret key" value={secret} onChange={(e) => setSecret(e.currentTarget.value)} required minLength={8} autoComplete="new-password" data-autofocus />
          <Group justify="space-between">
            <Button variant="subtle" size="compact-sm" onClick={() => setSecret(randomSecret())}>
              Generate
            </Button>
            <Group>
              <Button variant="default" onClick={onClose}>
                Cancel
              </Button>
              <Button type="submit" loading={busy}>
                Change
              </Button>
            </Group>
          </Group>
          <Text size="xs" c="dimmed">
            Tip: use the eye icon to reveal and copy a generated secret before saving.
          </Text>
        </Stack>
      </form>
    </Modal>
  );
}
