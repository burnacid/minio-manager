import { useEffect, useState } from 'react';
import { useParams } from 'react-router-dom';
import { Link, useNavigate } from '../nav';
import {
  ActionIcon,
  Alert,
  Anchor,
  Badge,
  Button,
  Card,
  Checkbox,
  Code,
  Grid,
  Group,
  JsonInput,
  Paper,
  Select,
  Stack,
  Tabs,
  Text,
  TextInput,
  Title,
} from '@mantine/core';
import { IconCode, IconDeviceFloppy, IconPlus, IconTrash, IconWand } from '@tabler/icons-react';
import { api, enc, type Policy } from '../api';
import { act, confirmDanger, LoadState, notifyErr } from '../util';
import { BucketPicker, PageHeader } from '../components/common';

interface Rule {
  buckets: string[];
  prefix: string;
  access: string;
  createBucket?: boolean;
  deleteBucket?: boolean;
}

const accessOptions = [
  { value: 'read', label: 'Read (download & list)' },
  { value: 'write', label: 'Write (upload & delete)' },
  { value: 'readwrite', label: 'Read & write' },
  { value: 'list', label: 'List only' },
  { value: 'full', label: 'Full (s3:*, incl. bucket policy & delete)' },
];

const template = JSON.stringify(
  {
    Version: '2012-10-17',
    Statement: [{ Effect: 'Allow', Action: ['s3:GetObject'], Resource: ['arn:aws:s3:::my-bucket/*'] }],
  },
  null,
  2,
);

export default function PolicyEditor() {
  const params = useParams();
  const isNew = !params.name;
  const navigate = useNavigate();
  const [name, setName] = useState(params.name ?? '');
  const [json, setJson] = useState(isNew ? template : '');
  const [info, setInfo] = useState<Policy | null>(null);
  const [loadErr, setLoadErr] = useState<string | null>(null);
  const [loading, setLoading] = useState(!isNew);
  const [tab, setTab] = useState<string | null>(isNew ? 'builder' : 'json');
  const [rules, setRules] = useState<Rule[]>([{ buckets: [], prefix: '', access: 'readwrite' }]);
  const [listAll, setListAll] = useState(true);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (isNew) return;
    setLoading(true);
    api
      .get<Policy>(`/api/policies/${enc(params.name!)}`)
      .then((p) => {
        setInfo(p);
        setJson(JSON.stringify(p.policy, null, 2));
        setLoadErr(null);
      })
      .catch((e) => setLoadErr((e as Error).message))
      .finally(() => setLoading(false));
  }, [isNew, params.name]);

  const jsonValid = (() => {
    try {
      JSON.parse(json);
      return true;
    } catch {
      return false;
    }
  })();

  async function generate() {
    try {
      const doc = await api.post('/api/policies/build', { rules, listAllBuckets: listAll });
      setJson(JSON.stringify(doc, null, 2));
      setTab('json');
    } catch (e) {
      notifyErr(e);
    }
  }

  async function save() {
    if (!name.trim()) return notifyErr(new Error('Enter a policy name'));
    setBusy(true);
    const okay = await act(() => api.put(`/api/policies/${enc(name.trim())}`, { policy: JSON.parse(json) }), isNew ? 'Policy created' : 'Policy saved');
    setBusy(false);
    if (okay && isNew) navigate(`/policies/${enc(name.trim())}`, { replace: true });
  }

  const updateRule = (i: number, patch: Partial<Rule>) => setRules((rs) => rs.map((r, j) => (j === i ? { ...r, ...patch } : r)));
  const readOnly = !!info?.builtin;

  return (
    <>
      <PageHeader title={isNew ? 'New policy' : name} crumbs={[{ label: 'Policies', to: '/policies' }]}>
        {!isNew && !readOnly && (
          <Button
            color="red"
            variant="light"
            leftSection={<IconTrash size={16} />}
            onClick={() =>
              confirmDanger({
                title: 'Delete policy',
                message: (
                  <>
                    Delete policy <b>{name}</b>?
                  </>
                ),
                onConfirm: () => act(() => api.del(`/api/policies/${enc(name)}`), 'Policy deleted').then((okay) => okay && navigate('/policies')),
              })
            }
          >
            Delete
          </Button>
        )}
        {!readOnly && (
          <Button leftSection={<IconDeviceFloppy size={16} />} onClick={save} loading={busy} disabled={!jsonValid || loading}>
            {isNew ? 'Create' : 'Save'}
          </Button>
        )}
      </PageHeader>
      <LoadState loading={loading} error={loadErr} empty />
      {!loading && !loadErr && (
        <Grid>
          <Grid.Col span={{ base: 12, lg: 8 }}>
            <Stack>
              {isNew && <TextInput label="Policy name" value={name} onChange={(e) => setName(e.currentTarget.value)} required w={360} maw="100%" />}
              {readOnly && <Alert color="gray">This is a built-in MinIO policy and cannot be changed here.</Alert>}
              <Tabs value={tab} onChange={setTab}>
                <Tabs.List>
                  {!readOnly && (
                    <Tabs.Tab value="builder" leftSection={<IconWand size={16} />}>
                      Builder
                    </Tabs.Tab>
                  )}
                  <Tabs.Tab value="json" leftSection={<IconCode size={16} />}>
                    JSON
                  </Tabs.Tab>
                </Tabs.List>
                <Tabs.Panel value="builder" pt="md">
                  <Stack>
                    <Text size="sm" c="dimmed">
                      Pick buckets and an access level. Generating replaces the JSON document. Choose <Badge size="xs">*</Badge> for all buckets. Bucket names may use
                      wildcards and <Code>{'${aws:username}'}</Code>, which MinIO replaces with the name of the user making the request.
                    </Text>
                    <Group gap="xs">
                      <Text size="sm" fw={500}>
                        Templates:
                      </Text>
                      <Button
                        size="compact-sm"
                        variant="light"
                        onClick={() => {
                          setRules([{ buckets: ['${aws:username}-*'], prefix: '', access: 'readwrite', createBucket: true, deleteBucket: true }]);
                          setListAll(true);
                          if (isNew && !name) setName('per-user-buckets');
                        }}
                      >
                        Per-user buckets (username-*)
                      </Button>
                      <Button
                        size="compact-sm"
                        variant="light"
                        onClick={() => {
                          setRules([{ buckets: ['${aws:username}'], prefix: '', access: 'readwrite', createBucket: true, deleteBucket: true }]);
                          setListAll(true);
                          if (isNew && !name) setName('own-bucket');
                        }}
                      >
                        Bucket named after the user
                      </Button>
                    </Group>
                    {rules.map((r, i) => (
                      <Paper key={i} withBorder p="sm">
                        <Group align="flex-end" wrap="wrap">
                          <BucketPicker label="Buckets" value={r.buckets} onChange={(v) => updateRule(i, { buckets: v })} style={{ flex: 2, minWidth: 220 }} />
                          <TextInput label="Prefix (optional)" placeholder="folder/" value={r.prefix} onChange={(e) => updateRule(i, { prefix: e.currentTarget.value })} style={{ flex: 1, minWidth: 140 }} />
                          <Select label="Access" data={accessOptions} value={r.access} onChange={(v) => updateRule(i, { access: v ?? 'read' })} allowDeselect={false} style={{ flex: 1, minWidth: 180 }} />
                          <Checkbox
                            label="Allow creating these buckets"
                            checked={r.access === 'full' || !!r.createBucket}
                            disabled={r.access === 'full'}
                            onChange={(e) => updateRule(i, { createBucket: e.currentTarget.checked })}
                            mb={8}
                          />
                          <Checkbox
                            label="Allow deleting these buckets"
                            checked={r.access === 'full' || !!r.deleteBucket}
                            disabled={r.access === 'full'}
                            onChange={(e) => updateRule(i, { deleteBucket: e.currentTarget.checked })}
                            mb={8}
                          />
                          <ActionIcon variant="subtle" color="red" size="lg" onClick={() => setRules((rs) => rs.filter((_, j) => j !== i))} disabled={rules.length === 1} aria-label="Remove rule">
                            <IconTrash size={16} />
                          </ActionIcon>
                        </Group>
                      </Paper>
                    ))}
                    <Group justify="space-between">
                      <Button variant="default" leftSection={<IconPlus size={16} />} onClick={() => setRules((rs) => [...rs, { buckets: [], prefix: '', access: 'read' }])}>
                        Add rule
                      </Button>
                      <Checkbox label="Allow listing all bucket names" checked={listAll} onChange={(e) => setListAll(e.currentTarget.checked)} />
                    </Group>
                    <Group justify="flex-end">
                      <Button leftSection={<IconWand size={16} />} onClick={generate}>
                        Generate JSON
                      </Button>
                    </Group>
                  </Stack>
                </Tabs.Panel>
                <Tabs.Panel value="json" pt="md">
                  <JsonInput
                    value={json}
                    onChange={setJson}
                    readOnly={readOnly}
                    validationError="Invalid JSON"
                    formatOnBlur
                    autosize
                    minRows={14}
                    maxRows={40}
                    styles={{ input: { fontFamily: 'ui-monospace, Consolas, monospace', fontSize: 13 } }}
                  />
                </Tabs.Panel>
              </Tabs>
            </Stack>
          </Grid.Col>
          {info && (
            <Grid.Col span={{ base: 12, lg: 4 }}>
              <Card withBorder>
                <Title order={5} mb="sm">
                  Attached to
                </Title>
                <Text size="sm" fw={500}>
                  Users ({info.users.length})
                </Text>
                <Stack gap={2} mb="sm">
                  {info.users.map((u) => (
                    <Anchor key={u} component={Link} to={`/users/${enc(u)}`} size="sm">
                      {u}
                    </Anchor>
                  ))}
                </Stack>
                <Text size="sm" fw={500}>
                  Groups ({info.groups.length})
                </Text>
                <Stack gap={2}>
                  {info.groups.map((g) => (
                    <Anchor key={g} component={Link} to={`/groups/${enc(g)}`} size="sm">
                      {g}
                    </Anchor>
                  ))}
                </Stack>
              </Card>
            </Grid.Col>
          )}
        </Grid>
      )}
    </>
  );
}
