import { useMemo, useState } from 'react';
import { Link, useNavigate } from '../nav';
import { ActionIcon, Anchor, Badge, Button, Group, Modal, Stack, Table, Text, TextInput } from '@mantine/core';
import { IconPlus, IconRefresh, IconTrash } from '@tabler/icons-react';
import { api, enc, type Group as G } from '../api';
import { act, confirmDanger, LoadState, StatusBadge, useLoad } from '../util';
import { PageHeader, PolicyPicker, SearchBox, UserPicker } from '../components/common';

export default function Groups() {
  const { data, error, loading, reload } = useLoad(() => api.get<G[]>('/api/groups'));
  const [q, setQ] = useState('');
  const [creating, setCreating] = useState(false);
  const navigate = useNavigate();
  const rows = useMemo(() => (data ?? []).filter((g) => !q || g.name.toLowerCase().includes(q.toLowerCase())), [data, q]);

  return (
    <>
      <PageHeader title="Groups">
        <SearchBox value={q} onChange={setQ} placeholder="Search groups" />
        <ActionIcon variant="default" size="lg" onClick={reload} loading={loading} aria-label="Refresh">
          <IconRefresh size={18} />
        </ActionIcon>
        <Button leftSection={<IconPlus size={16} />} onClick={() => setCreating(true)}>
          Create group
        </Button>
      </PageHeader>
      <LoadState loading={loading} error={error} empty={!data} />
      {data && (
        <Table.ScrollContainer minWidth={700}>
          <Table highlightOnHover verticalSpacing="sm">
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Name</Table.Th>
                <Table.Th>Status</Table.Th>
                <Table.Th>Members</Table.Th>
                <Table.Th>Policies</Table.Th>
                <Table.Th w={50} />
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {rows.map((g) => (
                <Table.Tr key={g.name}>
                  <Table.Td>
                    <Anchor component={Link} to={`/groups/${enc(g.name)}`} fw={500}>
                      {g.name}
                    </Anchor>
                  </Table.Td>
                  <Table.Td>
                    <StatusBadge enabled={g.status === 'enabled'} />
                  </Table.Td>
                  <Table.Td>{g.members.length}</Table.Td>
                  <Table.Td>
                    <Group gap={4}>
                      {g.policies.map((p) => (
                        <Badge key={p} variant="outline" color="blue">
                          {p}
                        </Badge>
                      ))}
                    </Group>
                  </Table.Td>
                  <Table.Td>
                    <ActionIcon
                      variant="subtle"
                      color="red"
                      aria-label="Delete group"
                      onClick={() =>
                        confirmDanger({
                          title: 'Delete group',
                          message: (
                            <>
                              Delete group <b>{g.name}</b>? Its {g.members.length} member(s) are removed from the group first; the users themselves are kept.
                            </>
                          ),
                          onConfirm: () => act(() => api.del(`/api/groups/${enc(g.name)}`), 'Group deleted').then((okay) => { if (okay) void reload(); }),
                        })
                      }
                    >
                      <IconTrash size={16} />
                    </ActionIcon>
                  </Table.Td>
                </Table.Tr>
              ))}
              {rows.length === 0 && (
                <Table.Tr>
                  <Table.Td colSpan={5}>
                    <Text c="dimmed" ta="center" py="md">
                      No groups found
                    </Text>
                  </Table.Td>
                </Table.Tr>
              )}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      )}
      <CreateGroupModal
        opened={creating}
        onClose={() => setCreating(false)}
        onCreated={(n) => {
          setCreating(false);
          navigate(`/groups/${enc(n)}`);
        }}
      />
    </>
  );
}

function CreateGroupModal({ opened, onClose, onCreated }: { opened: boolean; onClose: () => void; onCreated: (n: string) => void }) {
  const [name, setName] = useState('');
  const [members, setMembers] = useState<string[]>([]);
  const [policies, setPolicies] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  return (
    <Modal opened={opened} onClose={onClose} title="Create group" size="lg">
      <form
        onSubmit={async (e) => {
          e.preventDefault();
          setBusy(true);
          const okay = await act(() => api.post('/api/groups', { name, members, policies }), 'Group created');
          setBusy(false);
          if (okay) {
            const n = name.trim();
            setName('');
            setMembers([]);
            setPolicies([]);
            onCreated(n);
          }
        }}
      >
        <Stack>
          <TextInput label="Group name" value={name} onChange={(e) => setName(e.currentTarget.value)} required data-autofocus />
          <UserPicker label="Members" value={members} onChange={setMembers} />
          <PolicyPicker label="Policies" value={policies} onChange={setPolicies} />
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
