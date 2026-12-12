import { Link } from 'react-router-dom';
import { ActionIcon, Alert, Badge, Button, Card, Group, SimpleGrid, Skeleton, Stack, Text, Title, Tooltip } from '@mantine/core';
import { IconAlertTriangle, IconArrowRight, IconPencil, IconPlus, IconRefresh, IconServer } from '@tabler/icons-react';
import { api, type OverviewItem } from '../api';
import { useApp } from '../auth';
import { PageHeader } from '../components/common';
import { formatBytes, formatUptime, useLoad } from '../util';

function Metric({ label, value }: { label: string; value?: number | string }) {
  return (
    <Stack gap={0}>
      <Text size="xs" c="dimmed" tt="uppercase" fw={600}>
        {label}
      </Text>
      <Text fw={600}>{value === undefined ? '–' : value}</Text>
    </Stack>
  );
}

function StatusBadge({ it }: { it: OverviewItem }) {
  if (it.status === 'credentials')
    return (
      <Badge color="orange" variant="light">
        credentials needed
      </Badge>
    );
  if (it.status === 'error')
    return (
      <Badge color="red" variant="light">
        unreachable
      </Badge>
    );
  const degraded = (it.drives ?? 0) > (it.drivesOnline ?? 0) || (it.nodes ?? 0) > (it.nodesOnline ?? 0);
  return (
    <Badge color={degraded ? 'yellow' : 'teal'} variant="light">
      {degraded ? 'degraded' : 'online'}
    </Badge>
  );
}

function ServerCard({ it }: { it: OverviewItem }) {
  return (
    <Card withBorder padding="lg">
      <Stack gap="sm" h="100%">
        <Group justify="space-between" wrap="nowrap" align="flex-start">
          <Stack gap={0} style={{ minWidth: 0 }}>
            <Group gap="xs" wrap="nowrap">
              <IconServer size={18} stroke={1.6} />
              <Text fw={700} truncate>
                {it.name}
              </Text>
            </Group>
            <Text size="xs" c="dimmed" ff="monospace" truncate>
              {it.endpoint}
            </Text>
          </Stack>
          <StatusBadge it={it} />
        </Group>

        {it.status === 'ok' ? (
          <>
            <Group gap="xs">
              <Badge variant="outline" color={it.isAdmin ? 'red' : 'gray'} size="sm">
                {it.accessKey} · {it.isAdmin ? 'admin' : 'user'}
              </Badge>
              {it.version && (
                <Text size="xs" c="dimmed">
                  {it.version.replace(/^\d{4}-\d\d-\d\dT[\d:-]+Z$/, (v) => v.slice(0, 10))}
                </Text>
              )}
            </Group>
            <SimpleGrid cols={3} spacing="xs" verticalSpacing="xs">
              <Metric label="Buckets" value={it.buckets} />
              <Metric label="Usage" value={it.usage === undefined ? undefined : formatBytes(it.usage)} />
              <Metric label="Objects" value={it.objects?.toLocaleString()} />
              {it.isAdmin && (
                <>
                  <Metric label="Users" value={it.users} />
                  <Metric label="Groups" value={it.groups} />
                  <Metric label="Policies" value={it.policies} />
                </>
              )}
              {it.nodes ? (
                <>
                  <Metric label="Nodes" value={`${it.nodesOnline}/${it.nodes}`} />
                  <Metric label="Drives" value={`${it.drivesOnline}/${it.drives}`} />
                  <Metric label="Uptime" value={it.uptime ? formatUptime(it.uptime) : undefined} />
                </>
              ) : null}
            </SimpleGrid>
          </>
        ) : (
          <Alert color={it.status === 'credentials' ? 'orange' : 'red'} variant="light" icon={<IconAlertTriangle size={16} />} p="xs">
            <Text size="sm">{it.error}</Text>
          </Alert>
        )}

        <Group justify="space-between" mt="auto">
          <Tooltip label="Edit connection">
            <ActionIcon variant="subtle" color="gray" component={Link} to={`/servers?edit=${it.id}`} aria-label="Edit connection">
              <IconPencil size={16} />
            </ActionIcon>
          </Tooltip>
          {it.status === 'ok' ? (
            <Button size="xs" variant="light" component={Link} to={`/s/${it.id}`} rightSection={<IconArrowRight size={14} />}>
              Open
            </Button>
          ) : it.status === 'credentials' ? (
            <Button size="xs" variant="light" color="orange" component={Link} to={`/servers?edit=${it.id}`}>
              Enter credentials
            </Button>
          ) : null}
        </Group>
      </Stack>
    </Card>
  );
}

export default function Overview() {
  const { servers } = useApp();
  const { data, error, loading, reload } = useLoad(() => api.get<OverviewItem[]>('/api/app/overview'), [servers]);

  const items = data ?? [];
  const ok = items.filter((i) => i.status === 'ok');
  const totalUsage = ok.reduce((a, i) => a + (i.usage ?? 0), 0);
  const totalBuckets = ok.reduce((a, i) => a + (i.buckets ?? 0), 0);

  return (
    <>
      <PageHeader title="Overview">
        <Tooltip label="Refresh">
          <ActionIcon variant="default" size="lg" onClick={() => void reload()} loading={loading && !!data} aria-label="Refresh">
            <IconRefresh size={18} />
          </ActionIcon>
        </Tooltip>
        <Button component={Link} to="/servers?add=1" leftSection={<IconPlus size={16} />}>
          Add server
        </Button>
      </PageHeader>

      {servers.length === 0 ? (
        <Card withBorder padding="xl">
          <Stack align="center" gap="sm">
            <IconServer size={40} stroke={1.3} />
            <Title order={4}>No servers yet</Title>
            <Text c="dimmed" ta="center" maw={460}>
              Add your MinIO servers with their credentials. You can then manage users, policies, access keys and buckets on each of them from here.
            </Text>
            <Button component={Link} to="/servers?add=1" leftSection={<IconPlus size={16} />}>
              Add server
            </Button>
          </Stack>
        </Card>
      ) : (
        <Stack>
          {error && <Alert color="red">{error}</Alert>}
          {data && (
            <Group gap="xl">
              <Text size="sm" c="dimmed">
                <b>{ok.length}</b> of {items.length} servers reachable
              </Text>
              <Text size="sm" c="dimmed">
                <b>{totalBuckets}</b> buckets
              </Text>
              <Text size="sm" c="dimmed">
                <b>{formatBytes(totalUsage)}</b> used
              </Text>
            </Group>
          )}
          <SimpleGrid cols={{ base: 1, md: 2, xl: 3 }}>
            {data
              ? items.map((it) => <ServerCard key={it.id} it={it} />)
              : servers.map((s) => <Skeleton key={s.id} h={230} radius="md" />)}
          </SimpleGrid>
        </Stack>
      )}
    </>
  );
}
