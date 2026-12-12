import { Alert, Badge, Card, Group, SimpleGrid, Table, Text, ThemeIcon, Title } from '@mantine/core';
import { Link } from '../nav';
import { IconBucket, IconDatabase, IconShieldLock, IconUser, IconUsersGroup } from '@tabler/icons-react';
import { api, type Count, type Dashboard as D } from '../api';
import { formatBytes, formatUptime, LoadState, useLoad } from '../util';
import { PageHeader } from '../components/common';
import { useAuth } from '../auth';

function Stat({ label, count, icon: Icon, to }: { label: string; count?: Count; icon: typeof IconUser; to: string }) {
  return (
    <Card withBorder component={Link} to={to} style={{ textDecoration: 'none' }}>
      <Group justify="space-between" align="flex-start">
        <div>
          <Text size="sm" c="dimmed" fw={500}>
            {label}
          </Text>
          <Text fz={30} fw={700} lh={1.2}>
            {count?.value ?? '–'}
          </Text>
          {count?.error && (
            <Text size="xs" c="red" lineClamp={1} title={count.error}>
              {count.error}
            </Text>
          )}
        </div>
        <ThemeIcon variant="light" size="lg">
          <Icon size={20} />
        </ThemeIcon>
      </Group>
    </Card>
  );
}

export default function Dashboard() {
  const { data, error, loading } = useLoad(() => api.get<D>('/api/dashboard'));
  const p = useAuth().me.permissions;
  const stats = [
    p.users && { label: 'Users', key: 'users' as const, icon: IconUser, to: '/users' },
    p.groups && { label: 'Groups', key: 'groups' as const, icon: IconUsersGroup, to: '/groups' },
    p.policies && { label: 'Policies', key: 'policies' as const, icon: IconShieldLock, to: '/policies' },
    p.buckets && { label: 'Buckets', key: 'buckets' as const, icon: IconBucket, to: '/buckets' },
  ].filter((x) => !!x);
  return (
    <>
      <PageHeader title="Dashboard" />
      <LoadState loading={loading} error={error} empty={!data} />
      {data && (
        <>
          {stats.length > 0 && (
            <SimpleGrid cols={{ base: 1, xs: 2, md: Math.min(4, stats.length) }} mb="lg">
              {stats.map((st) => (
                <Stat key={st.key} label={st.label} count={data[st.key]} icon={st.icon} to={st.to} />
              ))}
            </SimpleGrid>
          )}
          {data.usage && (
            <Card withBorder mb="lg">
              <Group>
                <ThemeIcon variant="light" size="lg">
                  <IconDatabase size={20} />
                </ThemeIcon>
                <div>
                  <Text size="sm" c="dimmed">
                    Data in your buckets
                  </Text>
                  <Text fw={600}>
                    {formatBytes(data.usage.size)} in {data.usage.objects.toLocaleString()} objects
                  </Text>
                </div>
              </Group>
            </Card>
          )}
          {data.server ? (
            <Card withBorder>
              <Title order={4} mb="sm">
                Server
              </Title>
              <Text size="sm" c="dimmed" mb="sm">
                Mode: {data.server.mode || '–'} · Region: {data.server.region || '–'} · Deployment: {data.server.deployment || '–'}
              </Text>
              <Table.ScrollContainer minWidth={600}>
                <Table>
                  <Table.Thead>
                    <Table.Tr>
                      <Table.Th>Endpoint</Table.Th>
                      <Table.Th>State</Table.Th>
                      <Table.Th>Version</Table.Th>
                      <Table.Th>Uptime</Table.Th>
                      <Table.Th>Drives</Table.Th>
                    </Table.Tr>
                  </Table.Thead>
                  <Table.Tbody>
                    {(data.server.servers ?? []).map((s) => (
                      <Table.Tr key={s.endpoint}>
                        <Table.Td>{s.endpoint}</Table.Td>
                        <Table.Td>
                          <Badge color={s.state === 'online' ? 'teal' : 'red'} variant="light">
                            {s.state}
                          </Badge>
                        </Table.Td>
                        <Table.Td>{s.version}</Table.Td>
                        <Table.Td>{formatUptime(s.uptime)}</Table.Td>
                        <Table.Td>
                          {s.drivesOk}/{s.drives} ok
                        </Table.Td>
                      </Table.Tr>
                    ))}
                  </Table.Tbody>
                </Table>
              </Table.ScrollContainer>
            </Card>
          ) : (
            data.serverError &&
            p.serverInfo && (
              <Alert color="gray" title="Server info unavailable">
                {data.serverError}
              </Alert>
            )
          )}
        </>
      )}
    </>
  );
}
