import { useEffect, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import {
  ActionIcon,
  Alert,
  Anchor,
  Badge,
  Button,
  Checkbox,
  Group,
  Modal,
  PasswordInput,
  Stack,
  Table,
  Text,
  TextInput,
  Tooltip,
} from '@mantine/core';
import { IconAlertTriangle, IconCheck, IconPencil, IconPlugConnected, IconPlus, IconTrash } from '@tabler/icons-react';
import { api, ApiError, type ServerEntry, type TestResult } from '../api';
import { useApp } from '../auth';
import { PageHeader } from '../components/common';
import { act, confirmDanger, notifyOk } from '../util';

export default function Servers() {
  const { servers, reloadServers } = useApp();
  const [params, setParams] = useSearchParams();
  const [editing, setEditing] = useState<ServerEntry | 'new' | null>(null);

  // Deep links: /servers?add=1 and /servers?edit=<id> (from the overview).
  useEffect(() => {
    const edit = params.get('edit');
    if (params.get('add')) setEditing('new');
    else if (edit) setEditing(servers.find((s) => s.id === edit) ?? null);
    if (params.size) setParams({}, { replace: true });
  }, [params, servers, setParams]);

  return (
    <>
      <PageHeader title="Servers">
        <Button leftSection={<IconPlus size={16} />} onClick={() => setEditing('new')}>
          Add server
        </Button>
      </PageHeader>
      {servers.length === 0 ? (
        <Alert variant="light" title="No servers yet">
          Add a MinIO server with an access key and secret key. Use an admin identity (e.g. the root user or an access key with admin rights) to manage users and
          policies; a normal user only sees what its policies allow.
        </Alert>
      ) : (
        <Table.ScrollContainer minWidth={700}>
          <Table striped highlightOnHover verticalSpacing="sm">
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Name</Table.Th>
                <Table.Th>Endpoint</Table.Th>
                <Table.Th>Access key</Table.Th>
                <Table.Th>Credentials</Table.Th>
                <Table.Th w={110} />
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {servers.map((s) => (
                <Table.Tr key={s.id}>
                  <Table.Td>
                    <Anchor component={Link} to={`/s/${s.id}`} fw={500}>
                      {s.name}
                    </Anchor>
                  </Table.Td>
                  <Table.Td>
                    <Text size="sm" ff="monospace">
                      {s.endpoint}
                    </Text>
                    {s.skipVerify && (
                      <Badge size="xs" color="orange" variant="light">
                        TLS not verified
                      </Badge>
                    )}
                  </Table.Td>
                  <Table.Td>
                    <Text size="sm" ff="monospace">
                      {s.accessKey}
                    </Text>
                  </Table.Td>
                  <Table.Td>
                    {s.hasSecret ? (
                      <Badge color="teal" variant="light">
                        saved
                      </Badge>
                    ) : (
                      <Badge color="orange" variant="light" leftSection={<IconAlertTriangle size={12} />}>
                        enter again
                      </Badge>
                    )}
                  </Table.Td>
                  <Table.Td>
                    <Group gap={4} justify="flex-end" wrap="nowrap">
                      <Tooltip label="Edit">
                        <ActionIcon variant="subtle" onClick={() => setEditing(s)} aria-label="Edit">
                          <IconPencil size={16} />
                        </ActionIcon>
                      </Tooltip>
                      <Tooltip label="Remove from this app">
                        <ActionIcon
                          variant="subtle"
                          color="red"
                          aria-label="Remove"
                          onClick={() =>
                            confirmDanger({
                              title: `Remove server ${s.name}?`,
                              message: 'This only removes the saved connection from MinIO Manager. Nothing on the MinIO server is changed.',
                              confirm: 'Remove',
                              onConfirm: () =>
                                act(() => api.del(`/api/app/servers/${s.id}`), 'Server removed').then((okay) => {
                                  if (okay) void reloadServers();
                                }),
                            })
                          }
                        >
                          <IconTrash size={16} />
                        </ActionIcon>
                      </Tooltip>
                    </Group>
                  </Table.Td>
                </Table.Tr>
              ))}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      )}
      <ServerModal
        server={editing}
        onClose={() => setEditing(null)}
        onSaved={() => {
          setEditing(null);
          void reloadServers();
        }}
      />
    </>
  );
}

export function ServerModal({ server, onClose, onSaved }: { server: ServerEntry | 'new' | null; onClose: () => void; onSaved: (s: ServerEntry) => void }) {
  const isNew = server === 'new';
  const existing = server && server !== 'new' ? server : null;
  const [name, setName] = useState('');
  const [endpoint, setEndpoint] = useState('');
  const [accessKey, setAccessKey] = useState('');
  const [secretKey, setSecretKey] = useState('');
  const [skipVerify, setSkipVerify] = useState(false);
  const [busy, setBusy] = useState(false);
  const [test, setTest] = useState<TestResult | null>(null);
  const [checkFailed, setCheckFailed] = useState<string | null>(null);

  useEffect(() => {
    if (!server) return;
    setName(existing?.name ?? '');
    setEndpoint(existing?.endpoint ?? '');
    setAccessKey(existing?.accessKey ?? '');
    setSecretKey('');
    setSkipVerify(existing?.skipVerify ?? false);
    setTest(null);
    setCheckFailed(null);
  }, [server, existing]);

  const body = (skipCheck = false) => ({ id: existing?.id, name, endpoint: endpoint.trim(), accessKey, secretKey, skipVerify, skipCheck });
  const needSecret = isNew || !existing?.hasSecret;

  async function runTest() {
    setBusy(true);
    setTest(null);
    try {
      setTest(await api.post<TestResult>('/api/app/servers/test', body()));
    } catch (e) {
      setTest({ ok: false, admin: false, error: (e as Error).message });
    } finally {
      setBusy(false);
    }
  }

  async function save(skipCheck = false) {
    setBusy(true);
    setCheckFailed(null);
    try {
      const saved = isNew
        ? await api.post<ServerEntry>('/api/app/servers', body(skipCheck))
        : await api.put<ServerEntry>(`/api/app/servers/${existing!.id}`, body(skipCheck));
      notifyOk(isNew ? `Server ${saved.name} added` : `Server ${saved.name} saved`);
      onSaved(saved);
    } catch (e) {
      if (e instanceof ApiError && (e.data as { checkFailed?: boolean } | null)?.checkFailed) setCheckFailed(e.message);
      else setTest({ ok: false, admin: false, error: (e as Error).message });
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal opened={!!server} onClose={onClose} title={isNew ? 'Add server' : `Edit ${existing?.name ?? ''}`} size="lg">
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <Stack>
          <TextInput label="Name" placeholder="Production" value={name} onChange={(e) => setName(e.currentTarget.value)} required data-autofocus />
          <TextInput
            label="Endpoint"
            description="The S3 API URL of MinIO (not the console port)."
            placeholder="https://s3.example.com or http://10.0.0.5:9000"
            value={endpoint}
            onChange={(e) => setEndpoint(e.currentTarget.value)}
            required
          />
          <TextInput label="Access key" value={accessKey} onChange={(e) => setAccessKey(e.currentTarget.value)} required autoComplete="off" />
          <PasswordInput
            label="Secret key"
            description={needSecret ? (isNew ? undefined : 'The saved secret was removed by a password reset; enter it again.') : 'Leave empty to keep the saved secret key.'}
            placeholder={needSecret ? undefined : '•••••••• (unchanged)'}
            value={secretKey}
            onChange={(e) => setSecretKey(e.currentTarget.value)}
            required={needSecret}
            autoComplete="new-password"
          />
          <Checkbox
            label="Skip TLS certificate verification"
            description="Only for self-signed certificates on a trusted network."
            checked={skipVerify}
            onChange={(e) => setSkipVerify(e.currentTarget.checked)}
          />
          {test &&
            (test.ok ? (
              <Alert color="teal" icon={<IconCheck size={18} />} title="Connection works">
                {test.admin ? 'This identity has admin rights' : 'This identity has no admin rights (only what its policies allow)'}
                {test.version ? ` · MinIO ${test.version}` : ''}
              </Alert>
            ) : (
              <Alert color="red" icon={<IconAlertTriangle size={18} />} title="Connection failed">
                {test.error}
              </Alert>
            ))}
          {checkFailed && (
            <Alert color="orange" icon={<IconAlertTriangle size={18} />} title="Not saved">
              <Stack gap="xs">
                <Text size="sm">{checkFailed}</Text>
                <Button size="xs" variant="light" color="orange" w="fit-content" onClick={() => void save(true)} loading={busy}>
                  Save anyway
                </Button>
              </Stack>
            </Alert>
          )}
          <Text size="xs" c="dimmed">
            The secret key is stored encrypted with a key derived from your app password.
          </Text>
          <Group justify="space-between">
            <Button variant="default" leftSection={<IconPlugConnected size={16} />} onClick={() => void runTest()} loading={busy} disabled={!endpoint || !accessKey || (needSecret && !secretKey)}>
              Test connection
            </Button>
            <Group gap="xs">
              <Button variant="default" onClick={onClose}>
                Cancel
              </Button>
              <Button type="submit" loading={busy}>
                {isNew ? 'Add server' : 'Save'}
              </Button>
            </Group>
          </Group>
        </Stack>
      </form>
    </Modal>
  );
}
