import { useMemo, useState } from 'react';
import { Link } from '../nav';
import { ActionIcon, Anchor, Badge, Button, Table, Text } from '@mantine/core';
import { IconPlus, IconRefresh, IconTrash } from '@tabler/icons-react';
import { api, enc, type Policy } from '../api';
import { act, confirmDanger, LoadState, useLoad } from '../util';
import { PageHeader, SearchBox } from '../components/common';

export default function Policies() {
  const { data, error, loading, reload } = useLoad(() => api.get<Policy[]>('/api/policies'));
  const [q, setQ] = useState('');
  const rows = useMemo(() => (data ?? []).filter((p) => !q || p.name.toLowerCase().includes(q.toLowerCase())), [data, q]);

  return (
    <>
      <PageHeader title="Policies">
        <SearchBox value={q} onChange={setQ} placeholder="Search policies" />
        <ActionIcon variant="default" size="lg" onClick={reload} loading={loading} aria-label="Refresh">
          <IconRefresh size={18} />
        </ActionIcon>
        <Button component={Link} to="/policies/new" leftSection={<IconPlus size={16} />}>
          Create policy
        </Button>
      </PageHeader>
      <LoadState loading={loading} error={error} empty={!data} />
      {data && (
        <Table.ScrollContainer minWidth={600}>
          <Table highlightOnHover verticalSpacing="sm">
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Name</Table.Th>
                <Table.Th>Type</Table.Th>
                <Table.Th>Users</Table.Th>
                <Table.Th>Groups</Table.Th>
                <Table.Th w={50} />
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {rows.map((p) => {
                const inUse = p.users.length + p.groups.length;
                return (
                  <Table.Tr key={p.name}>
                    <Table.Td>
                      <Anchor component={Link} to={`/policies/${enc(p.name)}`} fw={500}>
                        {p.name}
                      </Anchor>
                    </Table.Td>
                    <Table.Td>
                      <Badge variant="light" color={p.builtin ? 'gray' : 'blue'}>
                        {p.builtin ? 'built-in' : 'custom'}
                      </Badge>
                    </Table.Td>
                    <Table.Td>{p.users.length}</Table.Td>
                    <Table.Td>{p.groups.length}</Table.Td>
                    <Table.Td>
                      {!p.builtin && (
                        <ActionIcon
                          variant="subtle"
                          color="red"
                          aria-label="Delete policy"
                          onClick={() =>
                            confirmDanger({
                              title: 'Delete policy',
                              message: inUse ? (
                                <>
                                  Policy <b>{p.name}</b> is attached to {p.users.length} user(s) and {p.groups.length} group(s). MinIO may refuse to delete a policy that is in use;
                                  detach it first.
                                </>
                              ) : (
                                <>
                                  Delete policy <b>{p.name}</b>?
                                </>
                              ),
                              onConfirm: () => act(() => api.del(`/api/policies/${enc(p.name)}`), 'Policy deleted').then((okay) => { if (okay) void reload(); }),
                            })
                          }
                        >
                          <IconTrash size={16} />
                        </ActionIcon>
                      )}
                    </Table.Td>
                  </Table.Tr>
                );
              })}
              {rows.length === 0 && (
                <Table.Tr>
                  <Table.Td colSpan={5}>
                    <Text c="dimmed" ta="center" py="md">
                      No policies found
                    </Text>
                  </Table.Td>
                </Table.Tr>
              )}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      )}
    </>
  );
}
