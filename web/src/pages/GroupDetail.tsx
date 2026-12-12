import { useEffect, useState } from 'react';
import { useParams } from 'react-router-dom';
import { Link, useNavigate } from '../nav';
import { Anchor, Button, Card, Group, SimpleGrid, Stack, Switch, Text, Title } from '@mantine/core';
import { IconTrash } from '@tabler/icons-react';
import { api, enc, type Group as G } from '../api';
import { act, confirmDanger, LoadState, useLoad } from '../util';
import { PageHeader, PolicyPicker, UserPicker } from '../components/common';

function sameSet(a: string[], b: string[]) {
  return a.length === b.length && a.every((x) => b.includes(x));
}

export default function GroupDetail() {
  const name = useParams().name!;
  const navigate = useNavigate();
  const base = `/api/groups/${enc(name)}`;
  const { data: group, error, loading, reload } = useLoad(() => api.get<G>(base), [base]);
  const [members, setMembers] = useState<string[]>([]);
  const [policies, setPolicies] = useState<string[]>([]);

  useEffect(() => {
    if (group) {
      setMembers(group.members);
      setPolicies(group.policies);
    }
  }, [group]);

  return (
    <>
      <PageHeader title={name} crumbs={[{ label: 'Groups', to: '/groups' }]}>
        <Button
          color="red"
          variant="light"
          leftSection={<IconTrash size={16} />}
          onClick={() =>
            confirmDanger({
              title: 'Delete group',
              message: (
                <>
                  Delete group <b>{name}</b>? Members are removed from it first; the users themselves are kept.
                </>
              ),
              onConfirm: () => act(() => api.del(base), 'Group deleted').then((okay) => okay && navigate('/groups')),
            })
          }
        >
          Delete
        </Button>
      </PageHeader>
      <LoadState loading={loading} error={error} empty={!group} />
      {group && (
        <SimpleGrid cols={{ base: 1, md: 3 }}>
          <Card withBorder>
            <Title order={5} mb="sm">
              Status
            </Title>
            <Switch
              label={group.status === 'enabled' ? 'Enabled' : 'Disabled'}
              checked={group.status === 'enabled'}
              onChange={(e) => act(() => api.put(`${base}/status`, { enabled: e.currentTarget.checked }), 'Status updated').then(reload)}
            />
            <Text size="xs" c="dimmed" mt="sm">
              Members of a disabled group do not get its policies.
            </Text>
          </Card>
          <Card withBorder>
            <Title order={5} mb="sm">
              Members
            </Title>
            <UserPicker value={members} onChange={setMembers} />
            <Group justify="flex-end" mt="sm">
              <Button size="xs" disabled={sameSet(members, group.members)} onClick={() => act(() => api.put(`${base}/members`, { members }), 'Members updated').then(reload)}>
                Save members
              </Button>
            </Group>
            <Stack gap={2} mt="xs">
              {group.members.map((m) => (
                <Anchor key={m} component={Link} to={`/users/${enc(m)}`} size="sm">
                  {m}
                </Anchor>
              ))}
            </Stack>
          </Card>
          <Card withBorder>
            <Title order={5} mb="sm">
              Policies
            </Title>
            <PolicyPicker value={policies} onChange={setPolicies} />
            <Group justify="flex-end" mt="sm">
              <Button
                size="xs"
                disabled={sameSet(policies, group.policies)}
                onClick={() => act(() => api.put(`${base}/policies`, { policies }), 'Policies updated').then(reload)}
              >
                Save policies
              </Button>
            </Group>
          </Card>
        </SimpleGrid>
      )}
    </>
  );
}
