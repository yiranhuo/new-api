/*
Copyright (C) 2025 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/

import React, { useEffect, useState, useRef } from 'react';
import {
  Button,
  Card,
  Col,
  Collapse,
  Form,
  Row,
  Spin,
  Typography,
} from '@douyinfe/semi-ui';
import { useTranslation } from 'react-i18next';
import {
  compareObjects,
  API,
  showError,
  showSuccess,
  showWarning,
} from '../../helpers';

const { Text, Paragraph, Title } = Typography;

const ExternalApiSetting = () => {
  const { t } = useTranslation();
  const [loading, setLoading] = useState(false);
  const [inputs, setInputs] = useState({
    ExternalAPIToken: '',
  });
  const refForm = useRef();
  const [inputsRow, setInputsRow] = useState(inputs);

  const getOptions = async () => {
    const res = await API.get('/api/option/');
    const { success, message, data } = res.data;
    if (success) {
      let newInputs = {};
      data.forEach((item) => {
        if (Object.keys(inputs).includes(item.key)) {
          newInputs[item.key] = item.value;
        }
      });
      setInputs(newInputs);
      setInputsRow(structuredClone(newInputs));
      if (refForm.current) {
        refForm.current.setValues(newInputs);
      }
    } else {
      showError(message);
    }
  };

  async function onRefresh() {
    try {
      setLoading(true);
      await getOptions();
    } catch (error) {
      showError(t('刷新失败'));
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    onRefresh();
  }, []);

  function onSubmit() {
    const updateArray = compareObjects(inputs, inputsRow);
    if (!updateArray.length) return showWarning(t('你似乎并没有修改什么'));
    const requestQueue = updateArray.map((item) => {
      return API.put('/api/option/', {
        key: item.key,
        value: inputs[item.key],
      });
    });
    setLoading(true);
    Promise.all(requestQueue)
      .then((res) => {
        if (res.includes(undefined))
          return showError(t('部分保存失败，请重试'));
        showSuccess(t('保存成功'));
        onRefresh();
      })
      .catch(() => {
        showError(t('保存失败，请重试'));
      })
      .finally(() => {
        setLoading(false);
      });
  }

  return (
    <Spin spinning={loading} size='large'>
      <Card style={{ marginTop: '10px' }}>
        <Form
          values={inputs}
          getFormApi={(formAPI) => (refForm.current = formAPI)}
          style={{ marginBottom: 15 }}
        >
          <Form.Section text={t('外部API设置')}>
            <Row gutter={16}>
              <Col xs={24} sm={12} md={12} lg={12} xl={12}>
                <Form.Input
                  field='ExternalAPIToken'
                  label={t('外部API Token')}
                  placeholder={t('请输入外部API Token')}
                  mode='password'
                  extraText={t(
                    '用于外部系统调用API时的认证令牌，通过 Authorization: Bearer <Token> 传递',
                  )}
                  onChange={(value) =>
                    setInputs({ ...inputs, ExternalAPIToken: value })
                  }
                />
              </Col>
            </Row>
            <Row>
              <Button size='default' onClick={onSubmit}>
                {t('保存外部API设置')}
              </Button>
            </Row>
          </Form.Section>
        </Form>
      </Card>

      <Card style={{ marginTop: '10px' }}>
        <Title heading={5} style={{ marginBottom: 12 }}>
          {t('外部API接口文档')}
        </Title>

        <Collapse>
          <Collapse.Panel
            header='POST /api/external/redemption/generate'
            itemKey='redemption'
          >
            <div style={{ padding: '8px 0' }}>
              <Paragraph style={{ marginBottom: 8 }}>
                <Text strong>{t('功能')}:</Text>{' '}
                {t('批量生成兑换码')}
              </Paragraph>
              <Paragraph style={{ marginBottom: 8 }}>
                <Text strong>Headers:</Text>
              </Paragraph>
              <Paragraph
                code
                copyable
                style={{
                  marginBottom: 8,
                  whiteSpace: 'pre-wrap',
                  fontFamily: 'monospace',
                }}
              >
                {`Authorization: Bearer <ExternalAPIToken>
Content-Type: application/json`}
              </Paragraph>
              <Paragraph style={{ marginBottom: 8 }}>
                <Text strong>Request Body:</Text>
              </Paragraph>
              <Paragraph
                code
                copyable
                style={{
                  marginBottom: 8,
                  whiteSpace: 'pre-wrap',
                  fontFamily: 'monospace',
                }}
              >
                {`{
  "name": "code-prefix",
  "quota": 500000,
  "count": 5
}`}
              </Paragraph>
              <Paragraph style={{ marginBottom: 8 }}>
                <Text strong>Response:</Text>
              </Paragraph>
              <Paragraph
                code
                style={{
                  whiteSpace: 'pre-wrap',
                  fontFamily: 'monospace',
                }}
              >
                {`{
  "success": true,
  "message": "",
  "data": ["code1", "code2", ...]
}`}
              </Paragraph>
            </div>
          </Collapse.Panel>

          <Collapse.Panel
            header='POST /api/external/token/create'
            itemKey='token'
          >
            <div style={{ padding: '8px 0' }}>
              <Paragraph style={{ marginBottom: 8 }}>
                <Text strong>{t('功能')}:</Text>{' '}
                {t('创建API令牌')}
              </Paragraph>
              <Paragraph style={{ marginBottom: 8 }}>
                <Text strong>Headers:</Text>
              </Paragraph>
              <Paragraph
                code
                copyable
                style={{
                  marginBottom: 8,
                  whiteSpace: 'pre-wrap',
                  fontFamily: 'monospace',
                }}
              >
                {`Authorization: Bearer <ExternalAPIToken>
Content-Type: application/json`}
              </Paragraph>
              <Paragraph style={{ marginBottom: 8 }}>
                <Text strong>Request Body:</Text>
              </Paragraph>
              <Paragraph
                code
                copyable
                style={{
                  marginBottom: 8,
                  whiteSpace: 'pre-wrap',
                  fontFamily: 'monospace',
                }}
              >
                {`{
  "user_id": 1,
  "name": "my-token",
  "remain_quota": 500000,
  "expired_time": -1,
  "unlimited_quota": false
}`}
              </Paragraph>
              <Paragraph style={{ marginBottom: 8 }}>
                <Text strong>Response:</Text>
              </Paragraph>
              <Paragraph
                code
                style={{
                  whiteSpace: 'pre-wrap',
                  fontFamily: 'monospace',
                }}
              >
                {`{
  "success": true,
  "message": "",
  "data": {
    "id": 123,
    "key": "sk-..."
  }
}`}
              </Paragraph>
            </div>
          </Collapse.Panel>
        </Collapse>
      </Card>
    </Spin>
  );
};

export default ExternalApiSetting;
