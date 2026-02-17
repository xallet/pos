const AdminJS = require('adminjs');
const AdminJSExpress = require('@adminjs/express');
const AdminJSSQL = require('@adminjs/sql');
const express = require('express');

AdminJS.registerAdapter(AdminJSSQL);

const PORT = process.env.PORT || 8085;

const start = async () => {
  const app = express();

  const adminOptions = {
    databases: [{
      connectionString: process.env.DATABASE_URL,
      dialect: 'postgresql',
    }],
    rootPath: '/admin',
    branding: {
      companyName: 'Roadmap Admin',
      logo: false,
      softwareBrothers: false,
    },
    resources: [
      {
        resource: 'assets',
        options: {
          properties: {
            description: { type: 'textarea' }
          }
        }
      },
      {
          resource: 'asset_locations',
          options: {
              navigation: 'Geodata'
          }
      },
      {
          resource: 'pins',
          options: {
              navigation: 'Geodata'
          }
      },
      {
          resource: 'users',
          options: {
              navigation: 'Identity'
          }
      }
    ]
  };

  const admin = new AdminJS(adminOptions);

  const adminRouter = AdminJSExpress.buildRouter(admin);
  app.use(admin.options.rootPath, adminRouter);

  app.listen(PORT, () => {
    console.log(`AdminJS is under http://localhost:${PORT}/admin`);
  });
};

start();
